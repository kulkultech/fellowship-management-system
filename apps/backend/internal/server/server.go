package server

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/getsentry/sentry-go"
	sentryhttp "github.com/getsentry/sentry-go/http"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/kulkul/backend/internal/ai"
	"github.com/kulkul/backend/internal/auth"
	"github.com/kulkul/backend/internal/botcheck"
	"github.com/kulkul/backend/internal/calendar"
	"github.com/kulkul/backend/internal/coderunner"
	"github.com/kulkul/backend/internal/config"
	"github.com/kulkul/backend/internal/email"
	"github.com/kulkul/backend/internal/github"
	"github.com/kulkul/backend/internal/handler"
	"github.com/kulkul/backend/internal/httpx"
	"github.com/kulkul/backend/internal/middleware"
	"github.com/kulkul/backend/internal/openbadges"
	"github.com/kulkul/backend/internal/repository"
	"github.com/kulkul/backend/internal/sessionws"
	"github.com/kulkul/backend/pkg/storage"
)

func New(cfg *config.Config, pool *pgxpool.Pool, logger *slog.Logger) http.Handler {
	authSvc := auth.NewService(cfg.JWTSecret, cfg.JWTTTL)

	// Email Service (AWS SES)
	emailSvc := email.NewService(cfg.SES, logger)

	// Repositories
	userRepo := repository.NewUserRepository(pool)
	orgRepo := repository.NewOrgRepository(pool)
	programRepo := repository.NewProgramRepository(pool)
	trackRepo := repository.NewTrackRepository(pool)
	applicantRepo := repository.NewApplicantRepository(pool)
	mcqRepo := repository.NewMCQRepository(pool)
	questionSetRepo := repository.NewQuestionSetRepository(pool)
	submissionRepo := repository.NewSubmissionRepository(pool)
	aiInterviewRepo := repository.NewAIInterviewRepository(pool)

	// AI Evaluator
	aiEvaluator := ai.NewCloudflareEvaluator(cfg.Cloudflare, logger)

	// Storage Service (Cloudflare R2 with Local fallback)
	store, err := storage.New(cfg.Storage)
	if err != nil {
		logger.Error("failed to initialize storage provider, falling back to local", slog.Any("error", err))
		store, _ = storage.NewLocalStorage(cfg.Storage.LocalPath)
	}

	// Handlers
	invitationRepo := repository.NewInvitationRepository(pool)
	mentorRepo := repository.NewMentorRepository(pool)
	sessionRepo := repository.NewSessionRepository(pool, applicantRepo)
	credentialRepo := repository.NewCredentialRepository(pool)
	healthHandler := handler.NewHealthHandler(pool, cfg.AppEnv)
	turnstile := botcheck.New(cfg.TurnstileSiteKey, cfg.TurnstileSecretKey, logger)
	authHandler := handler.NewAuthHandler(userRepo, orgRepo, authSvc, emailSvc, cfg.JWTTTL, cfg.CookieSecure, cfg.CookieDomain, cfg.SES.FrontendURL)
	authHandler.SetInvitationRepo(invitationRepo)
	authHandler.SetMentorRepo(mentorRepo)
	programHandler := handler.NewProgramHandler(orgRepo, programRepo, trackRepo, mcqRepo, applicantRepo, submissionRepo, aiInterviewRepo, userRepo, emailSvc, cfg.SES.FrontendURL)
	testHandler := handler.NewTestHandler(submissionRepo, mcqRepo, questionSetRepo, programRepo, trackRepo, applicantRepo, aiInterviewRepo, orgRepo, emailSvc, cfg.SES.FrontendURL)
	aiInterviewHandler := handler.NewAIInterviewHandler(aiInterviewRepo, applicantRepo, programRepo, trackRepo, aiEvaluator, store)
	aiInterviewHandler.SetDemoEnabled(cfg.AIInterviewDemo)
	uploadHandler := handler.NewUploadHandler(store, logger)
	adminHandler := handler.NewAdminHandler(applicantRepo, submissionRepo, mcqRepo, questionSetRepo, trackRepo, aiInterviewRepo, programRepo, orgRepo, userRepo, emailSvc, cfg.SES.FrontendURL)
	adminHandler.SetInvitationRepo(invitationRepo)
	adminHandler.SetMentorRepo(mentorRepo)
	adminHandler.SetCredentialRepo(credentialRepo)
	candidateHandler := handler.NewCandidateHandler(orgRepo, programRepo, trackRepo, applicantRepo, submissionRepo, aiInterviewRepo)
	mentorHandler := handler.NewMentorHandler(mentorRepo, userRepo, programRepo, applicantRepo).
		WithProgress(submissionRepo, aiInterviewRepo, repository.NewAssignmentRepository(pool, applicantRepo, userRepo), sessionRepo)
	calendarCfg := calendar.Config{
		CalendarID:         cfg.GoogleCalendar.CalendarID,
		ServiceAccountJSON: cfg.GoogleCalendar.ServiceAccountJSON,
		Impersonate:        cfg.GoogleCalendar.Impersonate,
		AutoRecord:         cfg.GoogleCalendar.MeetAutoRecord,
		ShareRecordings:    cfg.GoogleCalendar.ShareRecordings,
	}
	calendarSvc := calendar.NewService(calendarCfg, logger)
	// Live session workspace hub. With REDIS_URL set, instances relay updates to each other so
	// participants connected to different backend instances share one workspace.
	wsOpts := sessionws.Options{AllowedOrigins: append([]string{cfg.SES.FrontendURL}, cfg.CORSAllowedOrigins...)}
	if cfg.RedisURL != "" {
		broker, err := sessionws.NewRedisBroker(cfg.RedisURL)
		if err != nil {
			logger.Error("session workspace: redis unavailable, running in single-instance mode", "error", err)
		} else {
			wsOpts.Broker = broker
			logger.Info("session workspace: relaying live updates through redis")
		}
	}
	wsHub := sessionws.NewHub(sessionRepo, logger, wsOpts)
	analyticsRepo := repository.NewAnalyticsRepository(pool)
	sessionHandler := handler.NewSessionHandler(sessionRepo, programRepo, applicantRepo, mentorRepo, userRepo, calendarSvc, emailSvc, cfg.SES.FrontendURL, authSvc, wsHub, repository.NewSessionFeedbackRepository(pool)).
		WithActivity(analyticsRepo)
	analyticsHandler := handler.NewAnalyticsHandler(analyticsRepo, programRepo, mentorRepo, sessionRepo)
	assignmentRepo := repository.NewAssignmentRepository(pool, applicantRepo, userRepo)
	assignmentHandler := handler.NewAssignmentHandler(assignmentRepo, programRepo, applicantRepo, mentorRepo, userRepo).
		WithEmail(emailSvc, orgRepo, cfg.SES.FrontendURL)
	// Reminder emails: sessions starting tomorrow / in an hour, assignments due within a day
	if pool != nil {
		handler.NewReminders(repository.NewReminderRepository(pool), sessionRepo, assignmentRepo, applicantRepo,
			programRepo, orgRepo, emailSvc, cfg.SES.FrontendURL, logger).Start(context.Background())
		// Google Meet recordings appear on their sessions once Meet has processed them
		if recordings := calendar.NewRecordings(calendarCfg, logger); recordings != nil {
			handler.NewRecordingSync(sessionRepo, recordings, logger).Start(context.Background())
		}
	}
	githubClient := github.NewClient(cfg.GitHubToken)
	roomContentHandler := handler.NewRoomContentHandler(repository.NewRoomContentRepository(pool), programRepo, applicantRepo, mentorRepo, store, githubClient)
	fellowGroupHandler := handler.NewFellowGroupHandler(repository.NewFellowGroupRepository(pool), programRepo, applicantRepo, mentorRepo)
	githubHandler := handler.NewGitHubHandler(repository.NewGitHubRepository(pool), programRepo, applicantRepo, mentorRepo, githubClient)
	if pool != nil {
		githubHandler.StartAutoSync(context.Background())
	}
	credentialHandler := handler.NewCredentialHandler(credentialRepo, applicantRepo, programRepo, orgRepo, trackRepo, userRepo, emailSvc, cfg.SES.FrontendURL)
	credentialHandler.SetBadgeSigner(openbadges.NewSigner(cfg.JWTSecret))
	codeHandler := handler.NewCodeHandler(coderunner.New(cfg.CodeRunnerURL))

	var googleOAuth *auth.GoogleOAuth
	if cfg.GoogleOAuth.Enabled() {
		googleOAuth = auth.NewGoogleOAuth(
			cfg.GoogleOAuth.ClientID,
			cfg.GoogleOAuth.ClientSecret,
			cfg.GoogleOAuth.RedirectURL,
		)
	}
	oauthHandler := handler.NewOAuthHandler(
		googleOAuth,
		userRepo,
		orgRepo,
		authSvc,
		cfg.JWTTTL,
		cfg.CookieSecure,
		cfg.CookieDomain,
		cfg.GoogleOAuth.FrontendSuccessURL,
		logger,
		// Dev sign-in only locally: never in production, and never once real Google sign-in is set up
		cfg.AppEnv != "production" && googleOAuth == nil,
	)

	sentryHandler := sentryhttp.New(sentryhttp.Options{
		Repanic: true,
	})

	r := chi.NewRouter()
	r.Use(sentryHandler.Handle)
	r.Use(middleware.RequestID)
	r.Use(middleware.Recover(logger))
	r.Use(middleware.Logger(logger))
	r.Use(middleware.SecurityHeaders)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   cfg.CORSAllowedOrigins,
		AllowedMethods:   []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodOptions},
		AllowedHeaders:   []string{"Authorization", "Content-Type", "X-CSRF-Token", middleware.RequestIDHeader, botcheck.TokenHeader},
		ExposedHeaders:   []string{middleware.RequestIDHeader},
		AllowCredentials: true,
		MaxAge:           300,
	}))

	sentryTestHandler := func(w http.ResponseWriter, r *http.Request) {
		if cfg.SentryDSN == "" {
			httpx.JSON(w, http.StatusOK, map[string]any{
				"status":  "disabled",
				"message": "Sentry is not configured. Set SENTRY_DSN in your deployment environment to enable.",
			})
			return
		}
		eventID := sentry.CaptureMessage("FellowHire Backend Sentry Connection Test")
		sentry.Flush(2 * time.Second)
		eventIDStr := ""
		if eventID != nil {
			eventIDStr = string(*eventID)
		}
		httpx.JSON(w, http.StatusOK, map[string]any{
			"status":   "connected",
			"message":  "Test event sent to Sentry successfully!",
			"event_id": eventIDStr,
			"env":      cfg.AppEnv,
		})
	}

	// Health and probe endpoints (root level)
	r.Get("/health", healthHandler.Health)
	r.Get("/healthz", healthHandler.Liveness)
	r.Get("/livez", healthHandler.Liveness)
	r.Get("/readyz", healthHandler.Readiness)
	r.Get("/health/sentry-test", sentryTestHandler)

	if cfg.MetricsToken != "" {
		r.Group(func(m chi.Router) {
			m.Use(middleware.StaticToken(cfg.MetricsToken))
			m.Handle("/metrics", promhttp.Handler())
		})
	}

	workDir, _ := os.Getwd()
	uploadsDir := filepath.Join(workDir, "uploads")
	_ = os.MkdirAll(uploadsDir, 0755)

	// Unified media streaming & serving routes (Cloudflare R2 with local fallback)
	r.Get("/uploads/proxy", uploadHandler.ProxyRemoteMedia)
	r.Get("/uploads/*", uploadHandler.ServeMedia)
	r.Head("/uploads/*", uploadHandler.ServeMedia)
	r.Post("/uploads", uploadHandler.Upload)

	r.Route("/api/v1", func(api chi.Router) {
		// Health & Probes
		api.Route("/health", func(h chi.Router) {
			h.Get("/", healthHandler.Health)
			h.Get("/live", healthHandler.Liveness)
			h.Get("/liveness", healthHandler.Liveness)
			h.Get("/ready", healthHandler.Readiness)
			h.Get("/readiness", healthHandler.Readiness)
			h.Get("/sentry-test", sentryTestHandler)
		})

		// Public Media Upload & Streaming (Cloudflare R2)
		api.Route("/uploads", func(u chi.Router) {
			u.Post("/", uploadHandler.Upload)
			u.Get("/proxy", uploadHandler.ProxyRemoteMedia)
			u.Get("/*", uploadHandler.ServeMedia)
			u.Head("/*", uploadHandler.ServeMedia)
		})

		// Public Auth, Candidate/Company Registration & Activation
		api.Route("/auth", func(a chi.Router) {
			a.Use(middleware.LimitByClientIP(30, time.Minute))
			// Routes that create accounts or send email get a tighter hourly limit per IP, shared between them,
			// so a bot can't use sign-up or password reset to mail strangers
			// They also need Cloudflare Turnstile's invisible bot check, when its keys are set
			a.Get("/bot-check", turnstile.SiteKeyHandler)
			a.Group(func(mail chi.Router) {
				mail.Use(middleware.LimitByClientIP(10, time.Hour))
				mail.Use(turnstile.Require)
				mail.Post("/register-candidate", authHandler.RegisterCandidate)
				mail.Post("/register-company", authHandler.RegisterCompany)
				mail.Post("/resend-activation", authHandler.ResendActivation)
				mail.Post("/forgot-password", authHandler.ForgotPassword)
			})
			a.Post("/activate", authHandler.ActivateAccount)
			a.Get("/activate", authHandler.ActivateAccount)
			a.Get("/reset-password/verify", authHandler.VerifyResetToken)
			a.Post("/reset-password", authHandler.ResetPassword)
			a.Post("/login", authHandler.Login)
			a.Post("/logout", authHandler.Logout)
			a.Get("/invitations/{token}", authHandler.GetInvitation)
			a.Post("/invitations/{token}/accept", authHandler.AcceptInvitation)
			a.Get("/oauth/google", oauthHandler.Start)
			a.Get("/oauth/google/callback", oauthHandler.Callback)
			a.Get("/google", oauthHandler.Start)
			a.Get("/google/callback", oauthHandler.Callback)
		})
		// Candidate Funnel: Program & Registration Intake
		api.Route("/programs", func(p chi.Router) {
			p.Use(middleware.OptionalAuthenticator(authSvc))
			p.Get("/{orgSlug}/{programSlug}", programHandler.GetProgram)
			p.Get("/{orgSlug}/{programSlug}/candidate-status", programHandler.GetCandidateStatus)
			p.Post("/{orgSlug}/{programSlug}/start", programHandler.StartProgram)
			p.Post("/{orgSlug}/{programSlug}/apply", programHandler.Apply)
			p.Get("/{orgSlug}/{programSlug}/tracks/{trackSlug}", programHandler.GetTrackDetail)
			p.Post("/{orgSlug}/{programSlug}/tracks/{trackSlug}/apply", programHandler.Apply)
		})

		// Candidate Funnel: Timed Logic & MCQ Test
		api.Route("/tests", func(t chi.Router) {
			t.Get("/{testToken}", testHandler.GetTestSession)
			t.Post("/{testToken}/start", testHandler.StartTest)
			t.Post("/{testToken}/submit", testHandler.SubmitTest)
			t.Get("/{testToken}/result", testHandler.GetResult)
		})

		// Candidate Funnel: AI Interview Room
		// Interview routes are public: the invite token is the only credential. Each interview has its own
		// limits, sized above what the interview page sends: the session on load and on window focus, one
		// message per answer, a reset when the candidate enters the room, one recording upload at the end,
		// speech once per AI reply (up to 3 tries), and a live transcription chunk about every 2 seconds while
		// the candidate speaks. Messages, speech and transcription cost Cloudflare Workers AI usage. Limits
		// are per interview rather than per IP because candidates may share one address, such as a campus lab;
		// the per-IP cap only stops floods of requests with made-up tokens.
		api.Route("/interviews", func(ai chi.Router) {
			ai.Use(middleware.LimitByClientIP(600, time.Minute))
			perInterview := func(n int) func(http.Handler) http.Handler {
				return middleware.LimitPerURLParam("inviteToken", n, time.Minute)
			}
			ai.With(perInterview(60)).Get("/{inviteToken}", aiInterviewHandler.GetSession)
			ai.With(perInterview(20)).Post("/{inviteToken}/message", aiInterviewHandler.SendMessage)
			ai.With(perInterview(10)).Post("/{inviteToken}/presign-recording", aiInterviewHandler.PresignRecordingUpload)
			ai.With(perInterview(10)).Post("/{inviteToken}/recording", aiInterviewHandler.UploadRecording)
			ai.With(perInterview(10)).Post("/{inviteToken}/reset", aiInterviewHandler.ResetSession)
			ai.With(perInterview(30)).Post("/{inviteToken}/tts", aiInterviewHandler.SynthesizeSpeech)
			ai.With(perInterview(90)).Post("/{inviteToken}/transcribe", aiInterviewHandler.TranscribeSpeech)
		})


		// Open Badges v2.0 Standard Specification Endpoints
		api.Route("/badges", func(b chi.Router) {
			// Importers (e.g. wallets fetching a credential URL) may check with HEAD before GET
			b.Use(chimiddleware.GetHead)
			b.Get("/assertions/{id}", credentialHandler.GetBadgeAssertionJSON)
			b.Get("/classes/{slug}", credentialHandler.GetBadgeClassJSON)
			b.Get("/classes/{programId}/{type}", credentialHandler.GetProgramBadgeClassJSON)
			b.Get("/issuer.json", credentialHandler.GetBadgeIssuerJSON)
			b.Get("/issuers/{orgId}", credentialHandler.GetOrgIssuerJSON)
			// Open Badges 3.0 (W3C Verifiable Credentials): signed credentials and issuer did:web documents
			b.Get("/credentials/{id}", credentialHandler.GetOpenBadgeCredential)
			b.Get("/credentials/{id}/badge.svg", credentialHandler.GetBakedBadgeSVG)
			b.Get("/issuers/{orgId}/did.json", credentialHandler.GetIssuerDIDDocument)
			b.Get("/images/{type}", credentialHandler.GetBadgeImageSVG)
			b.Get("/verify/{id}", credentialHandler.VerifyBadgePublic)
		})

		// Public Certificate Verification
		api.Route("/certificates", func(c chi.Router) {
			c.Get("/verify/{certificateNumber}", credentialHandler.VerifyCertificatePublic)
		})

		// Real-time Session Workspace WebSocket & Collaborative State
		api.Get("/sessions/{sessionId}/ws", sessionHandler.HandleWorkspaceWS)
		api.Get("/sessions/{sessionId}/workspace", sessionHandler.GetWorkspaceState)
		api.Put("/sessions/{sessionId}/workspace", sessionHandler.UpdateWorkspaceState)

		// Protected Reviewer / Admin / Superadmin / Candidate Routes
		api.Group(func(protected chi.Router) {
			protected.Use(middleware.Authenticator(authSvc))
			protected.Use(middleware.CSRF)

			protected.Get("/auth/me", authHandler.Me)
			protected.Put("/auth/profile", authHandler.UpdateProfile)
			protected.Get("/candidate/applications", candidateHandler.GetCandidateApplications)
			protected.Delete("/candidate/applications/{id}", candidateHandler.DeleteCandidateApplication)

			// Candidate Portal Credentials (Open Badges & Certificates)
			protected.Get("/candidate/my-credentials", credentialHandler.GetMyCredentials)

			// Mentor Portal
			protected.Route("/mentor", func(m chi.Router) {
				m.Use(middleware.RequireRole("mentor", "org_admin", "superadmin"))
				m.Get("/overview", mentorHandler.GetOverview)
				m.Get("/programs", mentorHandler.ListPrograms)
				m.Get("/programs/{id}/fellows", mentorHandler.ListFellows)
			})

			// Fellowship Cohort Sessions & Attendance Tracker
			protected.Route("/programs/{programId}/sessions", func(s chi.Router) {
				s.Get("/", sessionHandler.ListSessions)
				s.Post("/", sessionHandler.CreateSession)
				s.Post("/recurrence-preview", sessionHandler.PreviewRecurrence)
				s.Get("/mentors", sessionHandler.ListSessionMentors)
				s.Get("/attendance-summary", sessionHandler.GetAttendanceSummary)
				s.Get("/mentor-attendance-summary", sessionHandler.GetMentorAttendanceSummary)
				s.Get("/{sessionId}", sessionHandler.GetSession)
				s.Put("/{sessionId}", sessionHandler.UpdateSession)
				s.Delete("/{sessionId}", sessionHandler.DeleteSession)
				s.Get("/{sessionId}/attendance", sessionHandler.GetSessionAttendance)
				s.Post("/{sessionId}/attendance", sessionHandler.BatchUpdateAttendance)
				s.Post("/{sessionId}/attendance/{applicantId}/validate", sessionHandler.ValidateAttendance)
				s.Get("/{sessionId}/mentor-attendance", sessionHandler.GetMentorAttendance)
				s.Post("/{sessionId}/mentor-attendance", sessionHandler.BatchUpdateMentorAttendance)
				s.Post("/{sessionId}/check-in", sessionHandler.FellowCheckIn)
			})
			protected.Get("/programs/{programId}/attendance-summary", sessionHandler.GetAttendanceSummary)
			protected.Get("/sessions/{sessionId}", sessionHandler.GetSession)
			protected.Get("/sessions/{sessionId}/mentor-check-in", sessionHandler.GetMentorCheckIn)
			protected.Post("/sessions/{sessionId}/mentor-check-in", sessionHandler.MentorCheckIn)
			protected.Post("/sessions/{sessionId}/end", sessionHandler.EndSession)
			protected.Delete("/sessions/{sessionId}/end", sessionHandler.ReopenSession)
			protected.Get("/sessions/{sessionId}/feedback", sessionHandler.GetSessionFeedback)
			protected.Put("/sessions/{sessionId}/feedback/mentor", sessionHandler.SaveFeedbackToMentor)
			protected.Put("/sessions/{sessionId}/feedback/organizer", sessionHandler.SaveFeedbackToOrganizer)
			protected.Put("/sessions/{sessionId}/feedback/fellows/{applicantId}", sessionHandler.SaveFeedbackToFellow)
			protected.Post("/sessions/{sessionId}/activity", sessionHandler.RecordWorkspaceActivity)
			protected.Get("/holidays", sessionHandler.GetHolidays)
			// Running workspace code files (Piston code runner)
			protected.Get("/code/languages", codeHandler.Languages)
			protected.Post("/code/run", codeHandler.Run)

			// Fellowship Cohort Assignments & Submissions
			protected.Route("/programs/{programId}/assignments", func(a chi.Router) {
				a.Get("/", assignmentHandler.ListAssignments)
				a.Post("/", assignmentHandler.CreateAssignment)
				a.Get("/{assignmentId}", assignmentHandler.GetAssignment)
				a.Put("/{assignmentId}", assignmentHandler.UpdateAssignment)
				a.Delete("/{assignmentId}", assignmentHandler.DeleteAssignment)
				a.Get("/{assignmentId}/submissions", assignmentHandler.ListSubmissions)
				a.Post("/{assignmentId}/submit", assignmentHandler.SubmitAssignment)
				a.Post("/{assignmentId}/submissions/{submissionId}/grade", assignmentHandler.GradeSubmission)
			})

			// Program room curriculum & resources (read: program fellows and staff; edit: admins and mentors)
			// Compressed: the curriculum can hold whole chapters of course material
			protected.With(chimiddleware.Compress(5, "application/json")).Get("/programs/{programId}/room-content", roomContentHandler.GetContent)
			protected.Put("/programs/{programId}/room-content/curriculum", roomContentHandler.SaveCurriculum)
			protected.Post("/programs/{programId}/room-content/curriculum/import", roomContentHandler.ImportCurriculum)
			protected.Put("/programs/{programId}/room-content/resources", roomContentHandler.SaveResources)

			// Fellow Groups: named sets of fellows for targeting sessions and assignments
			protected.Route("/programs/{programId}/fellow-groups", func(fg chi.Router) {
				fg.Get("/", fellowGroupHandler.ListGroups)
				fg.Post("/", fellowGroupHandler.CreateGroup)
				fg.Put("/{groupId}", fellowGroupHandler.UpdateGroup)
				fg.Delete("/{groupId}", fellowGroupHandler.DeleteGroup)
			})

			// Program analytics: every section's numbers for admins and mentors
			protected.Get("/programs/{programId}/analytics", analyticsHandler.GetProgramAnalytics)

			// Program GitHub Contribution Tracking
			protected.Route("/programs/{programId}/github", func(g chi.Router) {
				g.Get("/repos", githubHandler.ListRepos)
				g.Post("/repos", githubHandler.AddRepo)
				g.Delete("/repos/{repoId}", githubHandler.DeleteRepo)
				g.Post("/repos/{repoId}/sync", githubHandler.SyncRepo)
				g.Get("/activity", githubHandler.GetActivity)
				g.Put("/fellows/{applicantId}", githubHandler.UpdateFellowGitHub)
			})

			// Program & Applicant Credentials Management
			protected.Get("/programs/{programId}/certificates", credentialHandler.ListProgramCertificates)
			protected.Get("/applicants/{applicantId}/credentials", credentialHandler.GetApplicantCredentials)
			protected.Post("/applicants/{applicantId}/certificate", credentialHandler.GenerateOrUpdateCertificate)
			protected.Post("/certificates/{certificateId}/send-email", credentialHandler.SendCertificateEmail)

			protected.Route("/admin", func(adm chi.Router) {
				// Require org_admin or reviewer (superadmin auto-allowed)
				adm.Use(middleware.RequireRole("org_admin", "reviewer"))

				// Programs & Config
				adm.Get("/programs", adminHandler.ListPrograms)
				adm.Post("/programs", adminHandler.CreateProgram)
				adm.Put("/programs/{id}", adminHandler.UpdateProgramDetails)
				adm.Delete("/programs/{id}", adminHandler.DeleteProgram)
				adm.Put("/programs/{id}/pipeline-config", adminHandler.UpdatePipelineConfig)
				adm.Put("/programs/{id}/candidate-flow", adminHandler.UpdateCandidateFlow)
				adm.Put("/programs/{id}/rubric", adminHandler.UpdateProgramRubric)
				adm.Put("/programs/{id}/stages", adminHandler.UpdateProgramStages)
				adm.Put("/programs/{id}/form", adminHandler.UpdateProgramFormSchema)
				adm.Get("/programs/{id}/email-templates", adminHandler.GetProgramEmailTemplates)
				adm.Put("/programs/{id}/email-templates", adminHandler.UpdateProgramEmailTemplates)
				adm.Post("/programs/{id}/email-templates/test", adminHandler.SendTestProgramEmail)
				adm.Get("/programs/{id}/questions", adminHandler.ListProgramQuestions)
				adm.Put("/programs/{id}/questions", adminHandler.SaveProgramQuestions)
				adm.Get("/programs/{id}/mentors", adminHandler.ListProgramMentors)
				adm.Post("/programs/{id}/mentors", adminHandler.AssignProgramMentor)
				adm.Delete("/programs/{id}/mentors/{userId}", adminHandler.RemoveProgramMentor)

				// Program Tracks
				adm.Get("/programs/{id}/tracks", adminHandler.ListProgramTracks)
				adm.Post("/programs/{id}/tracks", adminHandler.CreateProgramTrack)
				adm.Put("/tracks/{id}", adminHandler.UpdateTrack)
				adm.Put("/tracks/{id}/rubric", adminHandler.UpdateTrackRubric)
				adm.Delete("/tracks/{id}", adminHandler.DeleteTrack)
				adm.Get("/tracks/{id}/questions", adminHandler.ListTrackQuestions)
				adm.Put("/tracks/{id}/questions", adminHandler.SaveTrackQuestions)

				// Question Sets / Question Banks
				adm.Get("/question-sets", adminHandler.ListQuestionSets)
				adm.Post("/question-sets", adminHandler.CreateQuestionSet)
				adm.Post("/question-sets/import-csv", adminHandler.CreateQuestionSetFromCSV)
				adm.Get("/question-sets/{id}", adminHandler.GetQuestionSet)
				adm.Put("/question-sets/{id}", adminHandler.UpdateQuestionSet)
				adm.Delete("/question-sets/{id}", adminHandler.DeleteQuestionSet)
				adm.Post("/question-sets/{id}/duplicate", adminHandler.DuplicateQuestionSet)
				adm.Post("/question-sets/{id}/import-csv", adminHandler.ImportQuestionSetCSV)

				// Applicants & Review
				adm.Get("/applicants", adminHandler.ListApplicants)
				adm.Get("/applicants/{id}", adminHandler.GetApplicantDetail)
				adm.Post("/applicants/{id}/stage", adminHandler.UpdateApplicantStage)
				adm.Put("/applicants/{id}/review", adminHandler.UpdateApplicantReview)
				adm.Post("/applicants/{id}/review", adminHandler.UpdateApplicantReview)
				adm.Post("/applicants/{id}/invite-program-room", adminHandler.InviteApplicantToProgramRoom)
				adm.Post("/applicants/{id}/reinvite-ai-interview", adminHandler.ReinviteAIInterview)
				adm.Post("/programs/{id}/fellows/invite", adminHandler.InviteProgramFellow)
				adm.Delete("/applicants/{id}", adminHandler.DeleteApplicant)

				// Superadmin Exclusive: Company Approvals
				adm.Group(func(super chi.Router) {
					super.Use(middleware.RequireRole("superadmin"))
					super.Get("/companies", adminHandler.ListCompanies)
					super.Post("/companies/{id}/approve", adminHandler.ApproveCompany)
					super.Post("/companies/{id}/reject", adminHandler.RejectCompany)
					super.Put("/companies/{id}", adminHandler.UpdateCompanyDetails)
					super.Delete("/companies/{id}", adminHandler.DeleteCompany)
					super.Get("/users/lookup", adminHandler.LookupUser)
					super.Post("/users/relink", adminHandler.RelinkUser)
				})

				// Organization Profile
				adm.Get("/organization", adminHandler.GetCurrentOrganization)
				adm.Put("/organization", adminHandler.UpdateOrganization)

				// Team Management & Admin Invitations
				adm.Get("/team", adminHandler.GetTeam)
				adm.Post("/invitations", adminHandler.CreateInvitation)
				adm.Delete("/invitations/{id}", adminHandler.RevokeInvitation)
				adm.Post("/invitations/{id}/resend", adminHandler.ResendInvitation)
				adm.Delete("/members/{id}", adminHandler.RemoveMember)
			})
		})
	})

	// Direct API prefix aliases for ingress / OAuth compatibility (/api/auth/...)
	r.Route("/api/auth", func(a chi.Router) {
		a.Use(middleware.LimitByClientIP(30, time.Minute))
		a.Get("/oauth/google", oauthHandler.Start)
		a.Get("/oauth/google/callback", oauthHandler.Callback)
		a.Get("/google", oauthHandler.Start)
		a.Get("/google/callback", oauthHandler.Callback)
	})

	return r
}

func NewLogger() *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
}

func Ping(ctx context.Context, pool *pgxpool.Pool) error {
	return pool.Ping(ctx)
}
