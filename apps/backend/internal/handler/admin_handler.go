package handler

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/mail"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/kulkul/backend/internal/auth"
	"github.com/kulkul/backend/internal/email"
	"github.com/kulkul/backend/internal/httpx"
	"github.com/kulkul/backend/internal/middleware"
	"github.com/kulkul/backend/internal/model"
	"github.com/kulkul/backend/internal/repository"
)

type AdminHandler struct {
	applicantRepo   *repository.ApplicantRepository
	submissionRepo  *repository.SubmissionRepository
	mcqRepo         *repository.MCQRepository
	questionSetRepo *repository.QuestionSetRepository
	trackRepo       *repository.TrackRepository
	aiInterviewRepo *repository.AIInterviewRepository
	programRepo     *repository.ProgramRepository
	orgRepo         *repository.OrgRepository
	userRepo        *repository.UserRepository
	invitationRepo  *repository.InvitationRepository
	mentorRepo      *repository.MentorRepository
	credentialRepo  *repository.CredentialRepository
	emailSvc        email.Service
	frontendURL     string
}

func NewAdminHandler(
	applicantRepo *repository.ApplicantRepository,
	submissionRepo *repository.SubmissionRepository,
	mcqRepo *repository.MCQRepository,
	questionSetRepo *repository.QuestionSetRepository,
	trackRepo *repository.TrackRepository,
	aiInterviewRepo *repository.AIInterviewRepository,
	programRepo *repository.ProgramRepository,
	orgRepo *repository.OrgRepository,
	userRepo *repository.UserRepository,
	emailSvc email.Service,
	frontendURL string,
) *AdminHandler {
	if frontendURL == "" {
		frontendURL = "https://fellowhire.kul.to"
	}
	return &AdminHandler{
		applicantRepo:   applicantRepo,
		submissionRepo:  submissionRepo,
		mcqRepo:         mcqRepo,
		questionSetRepo: questionSetRepo,
		trackRepo:       trackRepo,
		aiInterviewRepo: aiInterviewRepo,
		programRepo:     programRepo,
		orgRepo:         orgRepo,
		userRepo:        userRepo,
		invitationRepo:  repository.NewInvitationRepository(nil),
		emailSvc:        emailSvc,
		frontendURL:     strings.TrimRight(frontendURL, "/"),
	}
}

func (h *AdminHandler) SetInvitationRepo(repo *repository.InvitationRepository) {
	if repo != nil {
		h.invitationRepo = repo
	}
}

func (h *AdminHandler) SetMentorRepo(repo *repository.MentorRepository) {
	if repo != nil {
		h.mentorRepo = repo
	}
}

func (h *AdminHandler) SetCredentialRepo(repo *repository.CredentialRepository) {
	if repo != nil {
		h.credentialRepo = repo
	}
}

type ApplicantListItem struct {
	ID                   string                 `json:"id"`
	FullName             string                 `json:"full_name"`
	FirstName            string                 `json:"first_name,omitempty"`
	LastName             string                 `json:"last_name,omitempty"`
	DateOfBirth          string                 `json:"date_of_birth,omitempty"`
	Email                string                 `json:"email"`
	Phone                string                 `json:"phone"`
	GitHubURL            string                 `json:"github_url,omitempty"`
	LinkedInURL          string                 `json:"linkedin_url,omitempty"`
	ResumeURL            string                 `json:"resume_url,omitempty"`
	University           string                 `json:"university,omitempty"`
	Major                string                 `json:"major,omitempty"`
	Semester             string                 `json:"semester,omitempty"`
	ReferralSource       string                 `json:"referral_source,omitempty"`
	CustomResponses      map[string]interface{} `json:"custom_responses,omitempty"`
	TrackID              string                 `json:"track_id,omitempty"`
	TrackName            string                 `json:"track_name,omitempty"`
	CurrentStage         model.ApplicantStage   `json:"current_stage"`
	MCQScore             *int                   `json:"mcq_score,omitempty"`
	MCQPassed            *bool                  `json:"mcq_passed,omitempty"`
	TimeSpentSeconds     *int                   `json:"time_spent_seconds,omitempty"`
	MCQStatus            *string                `json:"mcq_status,omitempty"`
	MCQStartedAt         *string                `json:"mcq_started_at,omitempty"`
	MCQSubmittedAt       *string                `json:"mcq_submitted_at,omitempty"`
	AIScore              *int                   `json:"ai_score,omitempty"`
	AIRecommendation     *string                `json:"ai_recommendation,omitempty"`
	AIStatus             *string                `json:"ai_status,omitempty"`
	AIRecordingURL       *string                `json:"ai_recording_url,omitempty"`
	AICompletedAt        *string                `json:"ai_completed_at,omitempty"`
	AITechnicalAcumen    *int                   `json:"ai_technical_acumen,omitempty"`
	AICommunication      *int                   `json:"ai_communication,omitempty"`
	AIProblemSolving     *int                   `json:"ai_problem_solving,omitempty"`
	AIKeyStrengths       []string               `json:"ai_key_strengths,omitempty"`
	AIAreasForGrowth     []string               `json:"ai_areas_for_growth,omitempty"`
	AIExecutiveSummary   *string                `json:"ai_executive_summary,omitempty"`
	ProgramRoomInvitedAt *string                `json:"program_room_invited_at,omitempty"`
	Notes                string                 `json:"notes,omitempty"`
	ReviewerMark         *float64               `json:"reviewer_mark,omitempty"`
	ReviewerNotes        string                 `json:"reviewer_notes,omitempty"`
	CreatedAt            string                 `json:"created_at"`
}

// ListApplicants handles GET /admin/applicants. With ?page / ?page_size it returns one page of the
// candidates matching ?q, ?stage_group, ?track_id, sorted by ?sort ("column:asc,column:desc"),
// together with the filtered total and per-stage counts. Without them it returns the whole list.
func (h *AdminHandler) ListApplicants(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	programIDStr := q.Get("program_id")
	if programIDStr == "" {
		programIDStr = "00000000-0000-0000-0000-000000000003"
	}
	programID, err := uuid.Parse(programIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program_id")
		return
	}
	if _, ok := loadProgramForStaff(w, r, h.programRepo, programID); !ok {
		return
	}

	rows, err := h.loadApplicantRows(r.Context(), programID, q.Get("stage"))
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to load applicants")
		return
	}
	counts := applicantStageCounts(rows)
	customKeys := applicantCustomKeys(rows)

	filters := applicantFilters{
		query:      strings.ToLower(strings.TrimSpace(q.Get("q"))),
		stageGroup: strings.TrimSpace(q.Get("stage_group")),
		trackID:    strings.TrimSpace(q.Get("track_id")),
	}
	matched := make([]applicantRow, 0, len(rows))
	for _, row := range rows {
		if filters.match(row) {
			matched = append(matched, row)
		}
	}
	sortApplicantRows(matched, parseSortRules(q.Get("sort")))

	list := make([]ApplicantListItem, len(matched))
	for i, row := range matched {
		list[i] = row.item
	}

	resp := map[string]any{
		"applicants":   list,
		"total":        len(list),
		"stage_counts": counts,
		"custom_keys":  customKeys,
	}
	if page, ok := httpx.ParsePage(r); ok {
		for k, v := range httpx.PageMeta(page, len(list)) {
			resp[k] = v
		}
		resp["applicants"] = httpx.Slice(list, page)
	}
	httpx.JSON(w, http.StatusOK, resp)
}

// loadApplicantRows loads a program's applicants with their latest test and AI interview results,
// in three queries however many applicants there are.
func (h *AdminHandler) loadApplicantRows(ctx context.Context, programID uuid.UUID, stage string) ([]applicantRow, error) {
	applicants, err := h.applicantRepo.ListByProgram(ctx, programID, stage)
	if err != nil {
		return nil, err
	}

	tracks, _ := h.trackRepo.ListByProgram(ctx, programID)
	trackMap := make(map[string]string)
	for _, t := range tracks {
		trackMap[t.ID.String()] = t.Name
	}

	ids := make([]uuid.UUID, len(applicants))
	for i, a := range applicants {
		ids[i] = a.ID
	}
	subs, err := h.submissionRepo.LatestByApplicants(ctx, ids)
	if err != nil {
		return nil, err
	}
	interviews, err := h.aiInterviewRepo.BestByApplicants(ctx, ids)
	if err != nil {
		return nil, err
	}

	rows := make([]applicantRow, 0, len(applicants))
	for _, a := range applicants {
		trackName := ""
		trackID := ""
		if a.TrackID != nil {
			trackID = a.TrackID.String()
			trackName = trackMap[trackID]
		}

		var roomInvitedAt *string
		if a.ProgramRoomInvitedAt != nil && !a.ProgramRoomInvitedAt.IsZero() {
			s := a.ProgramRoomInvitedAt.Format("2006-01-02 15:04")
			roomInvitedAt = &s
		}

		item := ApplicantListItem{
			ID:                   a.ID.String(),
			FullName:             a.FullName,
			FirstName:            a.FirstName,
			LastName:             a.LastName,
			DateOfBirth:          a.DateOfBirth,
			Email:                a.Email,
			Phone:                a.Phone,
			GitHubURL:            a.GitHubURL,
			LinkedInURL:          a.LinkedInURL,
			ResumeURL:            a.ResumeURL,
			University:           a.University,
			Major:                a.Major,
			Semester:             a.Semester,
			ReferralSource:       a.ReferralSource,
			CustomResponses:      a.CustomResponses,
			TrackID:              trackID,
			TrackName:            trackName,
			CurrentStage:         a.CurrentStage,
			ProgramRoomInvitedAt: roomInvitedAt,
			Notes:                a.Notes,
			ReviewerMark:         a.ReviewerMark,
			ReviewerNotes:        a.ReviewerNotes,
			CreatedAt:            a.CreatedAt.Format("2006-01-02 15:04"),
		}

		if sub := subs[a.ID]; sub != nil {
			score := sub.TotalScore
			passed := sub.Passed
			spent := sub.TimeSpentSeconds
			item.MCQScore = &score
			item.MCQPassed = &passed
			item.TimeSpentSeconds = &spent
			statusStr := string(sub.Status)
			item.MCQStatus = &statusStr
			if !sub.StartedAt.IsZero() {
				sAt := sub.StartedAt.Format("2006-01-02 15:04")
				item.MCQStartedAt = &sAt
			}
			if sub.SubmittedAt != nil && !sub.SubmittedAt.IsZero() {
				subAt := sub.SubmittedAt.Format("2006-01-02 15:04")
				item.MCQSubmittedAt = &subAt
			}
		}

		if ai := interviews[a.ID]; ai != nil {
			score := ai.ScorecardScore
			item.AIScore = &score
			aiStatusStr := string(ai.Status)
			item.AIStatus = &aiStatusStr
			if ai.RecordingURL != "" {
				recURL := ai.RecordingURL
				item.AIRecordingURL = &recURL
			}
			if ai.CompletedAt != nil && !ai.CompletedAt.IsZero() {
				cAt := ai.CompletedAt.Format("2006-01-02 15:04")
				item.AICompletedAt = &cAt
			}
			if ai.SummaryEvaluation != nil {
				rec := ai.SummaryEvaluation.Recommendation
				item.AIRecommendation = &rec
				tech := ai.SummaryEvaluation.TechnicalAcumen
				comm := ai.SummaryEvaluation.Communication
				prob := ai.SummaryEvaluation.ProblemSolving
				item.AITechnicalAcumen = &tech
				item.AICommunication = &comm
				item.AIProblemSolving = &prob
				item.AIKeyStrengths = ai.SummaryEvaluation.KeyStrengths
				item.AIAreasForGrowth = ai.SummaryEvaluation.AreasForGrowth
				if ai.SummaryEvaluation.ExecutiveSummary != "" {
					exec := ai.SummaryEvaluation.ExecutiveSummary
					item.AIExecutiveSummary = &exec
				}
			}
		}

		rows = append(rows, applicantRow{item: item, createdAt: a.CreatedAt})
	}
	return rows, nil
}

func (h *AdminHandler) GetApplicantDetail(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	applicantID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid applicant id")
		return
	}

	applicant, ok := h.loadApplicantForStaff(w, r, applicantID)
	if !ok {
		return
	}

	var trackDetail map[string]any
	if applicant.TrackID != nil {
		if t, err := h.trackRepo.GetByID(r.Context(), *applicant.TrackID); err == nil && t != nil {
			trackDetail = map[string]any{
				"id":          t.ID.String(),
				"slug":        t.Slug,
				"name":        t.Name,
				"description": t.Description,
			}
		}
	}

	var submissionDetail map[string]any
	if sub, err := h.submissionRepo.GetByApplicantID(r.Context(), applicant.ID); err == nil && sub != nil {
		var allQuestions []model.MCQQuestion
		if sub.TrackID != nil {
			allQuestions, _ = h.mcqRepo.ListByTrack(r.Context(), *sub.TrackID)
		}
		if len(allQuestions) == 0 {
			allQuestions, _ = h.mcqRepo.ListByProgram(r.Context(), sub.ProgramID)
		}

		qMap := make(map[string]model.MCQQuestion)
		for _, q := range allQuestions {
			qMap[q.ID.String()] = q
		}

		type ItemizedAnswer struct {
			QuestionID       string            `json:"question_id"`
			Category         string            `json:"category"`
			QuestionText     string            `json:"question_text"`
			Options          []model.MCQOption `json:"options"`
			SelectedOptionID string            `json:"selected_option_id"`
			CorrectOptionID  string            `json:"correct_option_id"`
			IsCorrect        bool              `json:"is_correct"`
			Explanation      string            `json:"explanation"`
			PointsAwarded    int               `json:"points_awarded"`
		}

		itemized := make([]ItemizedAnswer, 0, len(sub.Answers))
		for _, ans := range sub.Answers {
			qIDStr := ans.QuestionID.String()
			q, exists := qMap[qIDStr]
			if !exists {
				continue
			}
			isCorrect := ans.SelectedOptionID == q.CorrectOptionID
			pts := 0
			if isCorrect {
				pts = q.Points
			}
			itemized = append(itemized, ItemizedAnswer{
				QuestionID:       qIDStr,
				Category:         q.Category,
				QuestionText:     q.QuestionText,
				Options:          q.Options,
				SelectedOptionID: ans.SelectedOptionID,
				CorrectOptionID:  q.CorrectOptionID,
				IsCorrect:        isCorrect,
				Explanation:      q.Explanation,
				PointsAwarded:    pts,
			})
		}

		submissionDetail = map[string]any{
			"id":                 sub.ID.String(),
			"status":             sub.Status,
			"started_at":         sub.StartedAt,
			"submitted_at":       sub.SubmittedAt,
			"total_score":        sub.TotalScore,
			"passed":             sub.Passed,
			"time_spent_seconds": sub.TimeSpentSeconds,
			"answers":            itemized,
		}
	}

	var customFieldLabels map[string]string
	if prog, err := h.programRepo.GetByID(r.Context(), applicant.ProgramID); err == nil && prog != nil && prog.ApplicationFormSchema != nil {
		customFieldLabels = make(map[string]string)
		for _, cf := range prog.ApplicationFormSchema.CustomFields {
			customFieldLabels[cf.ID] = cf.Label
		}
	}

	var aiDetail any
	if ai, err := h.aiInterviewRepo.GetByApplicantID(r.Context(), applicant.ID); err == nil && ai != nil {
		aiDetail = ai
	}
	aiAttempts := []model.AIInterviewAttempt{}
	if attempts, err := h.aiInterviewRepo.ListAttempts(r.Context(), applicant.ID); err == nil && attempts != nil {
		aiAttempts = attempts
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"applicant": map[string]any{
			"id":                      applicant.ID.String(),
			"organization_id":         applicant.OrganizationID.String(),
			"program_id":              applicant.ProgramID.String(),
			"full_name":               applicant.FullName,
			"first_name":              applicant.FirstName,
			"last_name":               applicant.LastName,
			"date_of_birth":           applicant.DateOfBirth,
			"email":                   applicant.Email,
			"phone":                   applicant.Phone,
			"github_url":              applicant.GitHubURL,
			"linkedin_url":            applicant.LinkedInURL,
			"resume_url":              applicant.ResumeURL,
			"university":              applicant.University,
			"major":                   applicant.Major,
			"semester":                applicant.Semester,
			"referral_source":         applicant.ReferralSource,
			"current_stage":           applicant.CurrentStage,
			"notes":                   applicant.Notes,
			"reviewer_mark":           applicant.ReviewerMark,
			"reviewer_notes":          applicant.ReviewerNotes,
			"custom_responses":        applicant.CustomResponses,
			"custom_field_labels":     customFieldLabels,
			"program_room_invited_at": applicant.ProgramRoomInvitedAt,
			"created_at":              applicant.CreatedAt.Format("2006-01-02 15:04:05"),
		},
		"track":                trackDetail,
		"submission":           submissionDetail,
		"ai_screen":            aiDetail,
		"ai_previous_attempts": aiAttempts,
	})
}

type UpdateStageRequest struct {
	Stage model.ApplicantStage `json:"stage"`
}

func (h *AdminHandler) UpdateApplicantStage(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	applicantID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid applicant id")
		return
	}

	if _, ok := h.loadApplicantForStaff(w, r, applicantID); !ok {
		return
	}

	var req UpdateStageRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.applicantRepo.UpdateStage(r.Context(), applicantID, req.Stage); err != nil {
		if errors.Is(err, repository.ErrApplicantNotFound) {
			httpx.Error(w, http.StatusNotFound, "applicant not found")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to update applicant stage")
		return
	}

	if req.Stage == model.StageApprovedForLive {
		applicant, err := h.applicantRepo.GetByID(r.Context(), applicantID)
		if err == nil && applicant != nil {
			progName := "KulKul Fellowship"
			var customTmpl *model.EmailTemplateConfig
			if prog, err := h.programRepo.GetByID(r.Context(), applicant.ProgramID); err == nil && prog != nil {
				progName = prog.Name
				if prog.EmailTemplates != nil {
					customTmpl = prog.EmailTemplates.FinalInterview
				}
			}
			trackName := ""
			if applicant.TrackID != nil {
				if tr, err := h.trackRepo.GetByID(r.Context(), *applicant.TrackID); err == nil && tr != nil {
					trackName = tr.Name
				}
			}

			// Auto-award Member Badge
			if h.credentialRepo != nil {
				scheme := "https"
				if r.TLS == nil && !strings.HasPrefix(r.Header.Get("X-Forwarded-Proto"), "https") && strings.Contains(r.Host, "localhost") {
					scheme = "http"
				}
				baseURL := fmt.Sprintf("%s://%s", scheme, r.Host)
				_, _ = h.credentialRepo.AwardBadge(r.Context(), &model.Badge{
					ApplicantID:    applicant.ID,
					ProgramID:      applicant.ProgramID,
					OrganizationID: applicant.OrganizationID,
					BadgeType:      model.BadgeTypeMember,
					Name:           fmt.Sprintf("%s Member Badge", progName),
					Description:    fmt.Sprintf("Recognizes official admission into the %s fellowship cohort.", progName),
					ImageURL:       fmt.Sprintf("%s/api/v1/badges/images/member.svg", baseURL),
					CriteriaURL:    fmt.Sprintf("%s/api/v1/badges/classes/cohort-member.json", baseURL),
					IssuedAt:       time.Now(),
				})
			}

			if h.emailSvc != nil && applicant.Email != "" {
				dashboardURL := fmt.Sprintf("%s", h.frontendURL)
				_ = h.emailSvc.SendCustomFinalInterviewInvitationEmail(
					applicant.Email,
					applicant.FullName,
					progName,
					trackName,
					dashboardURL,
					applicant.Notes,
					customTmpl,
				)
			}
		}
	} else if req.Stage == model.StageCompleted {
		applicant, err := h.applicantRepo.GetByID(r.Context(), applicantID)
		if err == nil && applicant != nil {
			progName := "KulKul Fellowship"
			if prog, err := h.programRepo.GetByID(r.Context(), applicant.ProgramID); err == nil && prog != nil {
				progName = prog.Name
			}
			trackName := ""
			if applicant.TrackID != nil {
				if tr, err := h.trackRepo.GetByID(r.Context(), *applicant.TrackID); err == nil && tr != nil {
					trackName = tr.Name
				}
			}
			orgName := "KulKul Tech"
			if org, err := h.orgRepo.GetByID(r.Context(), applicant.OrganizationID); err == nil && org != nil {
				orgName = org.Name
			}

			scheme := "https"
			if r.TLS == nil && !strings.HasPrefix(r.Header.Get("X-Forwarded-Proto"), "https") && strings.Contains(r.Host, "localhost") {
				scheme = "http"
			}
			baseURL := fmt.Sprintf("%s://%s", scheme, r.Host)

			if h.credentialRepo != nil {
				now := time.Now()
				// 1. Award Completion Badge
				completionBadge, _ := h.credentialRepo.AwardBadge(r.Context(), &model.Badge{
					ApplicantID:    applicant.ID,
					ProgramID:      applicant.ProgramID,
					OrganizationID: applicant.OrganizationID,
					BadgeType:      model.BadgeTypeCompletion,
					Name:           fmt.Sprintf("%s Graduate Badge", progName),
					Description:    fmt.Sprintf("Recognizes the successful graduation and completion of the %s cohort.", progName),
					ImageURL:       fmt.Sprintf("%s/api/v1/badges/images/completion.svg", baseURL),
					CriteriaURL:    fmt.Sprintf("%s/api/v1/badges/classes/program-graduate.json", baseURL),
					IssuedAt:       now,
				})

				// Also ensure Member Badge is awarded
				_, _ = h.credentialRepo.AwardBadge(r.Context(), &model.Badge{
					ApplicantID:    applicant.ID,
					ProgramID:      applicant.ProgramID,
					OrganizationID: applicant.OrganizationID,
					BadgeType:      model.BadgeTypeMember,
					Name:           fmt.Sprintf("%s Member Badge", progName),
					Description:    fmt.Sprintf("Recognizes official admission into the %s fellowship cohort.", progName),
					ImageURL:       fmt.Sprintf("%s/api/v1/badges/images/member.svg", baseURL),
					CriteriaURL:    fmt.Sprintf("%s/api/v1/badges/classes/cohort-member.json", baseURL),
					IssuedAt:       applicant.CreatedAt,
				})

				// 2. Generate Certificate
				certNumber := fmt.Sprintf("CERT-%d-%s", now.Year(), strings.ToUpper(uuid.New().String()[:8]))
				verificationCode := strings.ReplaceAll(uuid.New().String(), "-", "")
				// Keep an admin-customized recipient name if a certificate already exists
				recipientName := applicant.FullName
				if existing, _ := h.credentialRepo.GetCertificateByApplicantAndProgram(r.Context(), applicant.ID, applicant.ProgramID); existing != nil && existing.RecipientName != "" {
					recipientName = existing.RecipientName
				}
				cert, err := h.credentialRepo.CreateOrUpdateCertificate(r.Context(), &model.Certificate{
					CertificateNumber: certNumber,
					ApplicantID:       applicant.ID,
					ProgramID:         applicant.ProgramID,
					OrganizationID:    applicant.OrganizationID,
					RecipientName:     recipientName,
					RecipientEmail:    applicant.Email,
					ProgramName:       progName,
					TrackName:         trackName,
					IssueDate:         now,
					CompletionDate:    now,
					Status:            model.CertificateStatusIssued,
					VerificationCode:  verificationCode,
					OrganizationName:  orgName,
				})

				// 3. Dispatch Certificate email to fellow
				if err == nil && cert != nil && h.emailSvc != nil && applicant.Email != "" {
					certURL := fmt.Sprintf("%s/verify/certificate/%s", h.frontendURL, cert.CertificateNumber)
					badgeURL := ""
					if completionBadge != nil {
						badgeURL = fmt.Sprintf("%s/verify/badge/%s", h.frontendURL, completionBadge.ID.String())
					}
					_ = h.emailSvc.SendCertificateEmail(
						applicant.Email,
						cert.RecipientName,
						progName,
						trackName,
						cert.CertificateNumber,
						certURL,
						badgeURL,
						cert.IssueDate,
					)
					_ = h.credentialRepo.RecordCertificateEmailSent(r.Context(), cert.ID, now)
				}
			}
		}
	} else if req.Stage == model.StageAIInterviewInvited {
		applicant, err := h.applicantRepo.GetByID(r.Context(), applicantID)
		if err == nil && applicant != nil && applicant.Email != "" {
			progName := "KulKul Fellowship"
			var customTmpl *model.EmailTemplateConfig
			if prog, err := h.programRepo.GetByID(r.Context(), applicant.ProgramID); err == nil && prog != nil {
				progName = prog.Name
				if prog.EmailTemplates != nil {
					customTmpl = prog.EmailTemplates.AIInterviewInvitation
				}
			}
			trackName := ""
			if applicant.TrackID != nil {
				if tr, err := h.trackRepo.GetByID(r.Context(), *applicant.TrackID); err == nil && tr != nil {
					trackName = tr.Name
				}
			}
			interview, err := h.aiInterviewRepo.GetByApplicantID(r.Context(), applicantID)
			var inviteToken string
			var expiresAt time.Time
			if err == nil && interview != nil && interview.InvitationToken != "" {
				inviteToken = interview.InvitationToken
				expiresAt = interview.InvitationExpiresAt
			} else {
				tokenBytes := make([]byte, 16)
				_, _ = rand.Read(tokenBytes)
				inviteToken = hex.EncodeToString(tokenBytes)
				expiresAt = time.Now().Add(7 * 24 * time.Hour)
				_, _ = h.aiInterviewRepo.CreateInvitationWithTrack(
					r.Context(),
					applicant.ID,
					applicant.ProgramID,
					applicant.TrackID,
					inviteToken,
					expiresAt,
				)
			}
			interviewURL := fmt.Sprintf("%s/interview/%s", h.frontendURL, inviteToken)
			_ = h.emailSvc.SendCustomAIInterviewInvitationEmail(
				applicant.Email,
				applicant.FullName,
				progName,
				trackName,
				interviewURL,
				expiresAt,
				customTmpl,
			)
		}
	} else if req.Stage == model.StageRejected {
		applicant, err := h.applicantRepo.GetByID(r.Context(), applicantID)
		if err == nil && applicant != nil && applicant.Email != "" {
			progName := "KulKul Fellowship"
			var customTmpl *model.EmailTemplateConfig
			if prog, err := h.programRepo.GetByID(r.Context(), applicant.ProgramID); err == nil && prog != nil {
				progName = prog.Name
				if prog.EmailTemplates != nil {
					customTmpl = prog.EmailTemplates.Rejection
				}
			}
			trackName := ""
			if applicant.TrackID != nil {
				if tr, err := h.trackRepo.GetByID(r.Context(), *applicant.TrackID); err == nil && tr != nil {
					trackName = tr.Name
				}
			}
			_ = h.emailSvc.SendRejectionEmail(
				applicant.Email,
				applicant.FullName,
				progName,
				trackName,
				applicant.Notes,
				customTmpl,
			)
		}
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message": "Applicant stage updated successfully",
		"stage":   req.Stage,
	})
}

type UpdateApplicantReviewRequest struct {
	ReviewerMark  *float64 `json:"reviewer_mark"`
	ReviewerNotes string   `json:"reviewer_notes"`
	Notes         string   `json:"notes"`
}

func (h *AdminHandler) UpdateApplicantReview(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	applicantID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid applicant id")
		return
	}

	claims, _ := middleware.GetUser(r.Context())
	if claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	applicant, err := h.applicantRepo.GetByID(r.Context(), applicantID)
	if err != nil {
		if errors.Is(err, repository.ErrApplicantNotFound) {
			httpx.Error(w, http.StatusNotFound, "applicant not found")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to load applicant")
		return
	}

	if claims.Role != model.RoleSuperadmin && (claims.OrganizationID == nil || *claims.OrganizationID != applicant.OrganizationID) {
		httpx.Error(w, http.StatusForbidden, "cannot review applicant of another organization")
		return
	}

	var req UpdateApplicantReviewRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	notes := req.ReviewerNotes
	if notes == "" && req.Notes != "" {
		notes = req.Notes
	}

	updated, err := h.applicantRepo.UpdateReview(r.Context(), applicantID, req.ReviewerMark, notes)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to update applicant review")
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message": "Applicant review saved successfully",
		"applicant": map[string]any{
			"id":             updated.ID.String(),
			"reviewer_mark":  updated.ReviewerMark,
			"reviewer_notes": updated.ReviewerNotes,
			"notes":          updated.Notes,
		},
	})
}

func (h *AdminHandler) DeleteApplicant(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	applicantID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid applicant id")
		return
	}

	claims, _ := middleware.GetUser(r.Context())
	if claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	applicant, err := h.applicantRepo.GetByID(r.Context(), applicantID)
	if err != nil {
		if errors.Is(err, repository.ErrApplicantNotFound) {
			httpx.Error(w, http.StatusNotFound, "applicant not found")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to check applicant")
		return
	}

	// Superadmin can delete any applicant. Org admin/reviewer can only delete applicants of their org.
	if !isStaffOfOrg(claims, applicant.OrganizationID) {
		httpx.Error(w, http.StatusForbidden, "unauthorized to delete applicant of another organization")
		return
	}

	if err := h.applicantRepo.Delete(r.Context(), applicantID); err != nil {
		if errors.Is(err, repository.ErrApplicantNotFound) {
			httpx.Error(w, http.StatusNotFound, "applicant not found")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to delete applicant data")
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message": "Candidate application data deleted successfully",
		"id":      applicantID.String(),
	})
}

// inviteToProgramRoom records the Program Room invitation, awards the member badge,
// and emails the fellow a link to the room.
func (h *AdminHandler) inviteToProgramRoom(r *http.Request, applicantID, invitedBy uuid.UUID) (*model.Applicant, error) {
	updated, err := h.applicantRepo.InviteToProgramRoom(r.Context(), applicantID, invitedBy)
	if err != nil {
		return nil, err
	}

	// Auto-award Member Badge if not already awarded
	if h.credentialRepo != nil {
		progName := "KulKul Fellowship"
		if prog, err := h.programRepo.GetByID(r.Context(), updated.ProgramID); err == nil && prog != nil {
			progName = prog.Name
		}
		scheme := "https"
		if r.TLS == nil && !strings.HasPrefix(r.Header.Get("X-Forwarded-Proto"), "https") && strings.Contains(r.Host, "localhost") {
			scheme = "http"
		}
		baseURL := fmt.Sprintf("%s://%s", scheme, r.Host)
		_, _ = h.credentialRepo.AwardBadge(r.Context(), &model.Badge{
			ApplicantID:    updated.ID,
			ProgramID:      updated.ProgramID,
			OrganizationID: updated.OrganizationID,
			BadgeType:      model.BadgeTypeMember,
			Name:           fmt.Sprintf("%s Member Badge", progName),
			Description:    fmt.Sprintf("Recognizes official admission into the %s fellowship cohort.", progName),
			ImageURL:       fmt.Sprintf("%s/api/v1/badges/images/member.svg", baseURL),
			CriteriaURL:    fmt.Sprintf("%s/api/v1/badges/classes/cohort-member.json", baseURL),
			IssuedAt:       time.Now(),
		})
	}

	// Send branded Program Room invitation email
	if h.emailSvc != nil && updated.Email != "" {
		progName := "KulKul Fellowship"
		orgSlug := "kulkul"
		progSlug := ""
		if prog, err := h.programRepo.GetByID(r.Context(), updated.ProgramID); err == nil && prog != nil {
			progName = prog.Name
			progSlug = prog.Slug
		}
		if org, err := h.orgRepo.GetByID(r.Context(), updated.OrganizationID); err == nil && org != nil {
			orgSlug = org.Slug
		}
		trackName := ""
		if updated.TrackID != nil {
			if tr, err := h.trackRepo.GetByID(r.Context(), *updated.TrackID); err == nil && tr != nil {
				trackName = tr.Name
			}
		}

		roomURL := fmt.Sprintf("%s/candidate/dashboard", h.frontendURL)
		if orgSlug != "" && progSlug != "" {
			roomURL = fmt.Sprintf("%s/programs/%s/%s/room", h.frontendURL, orgSlug, progSlug)
		}

		_ = h.emailSvc.SendProgramRoomInvitationEmail(
			updated.Email,
			updated.FullName,
			progName,
			trackName,
			roomURL,
		)
	}

	return updated, nil
}

func (h *AdminHandler) InviteApplicantToProgramRoom(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	applicantID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid applicant id")
		return
	}

	claims, _ := middleware.GetUser(r.Context())
	if claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	applicant, err := h.applicantRepo.GetByID(r.Context(), applicantID)
	if err != nil {
		if errors.Is(err, repository.ErrApplicantNotFound) {
			httpx.Error(w, http.StatusNotFound, "applicant not found")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to check applicant")
		return
	}

	// Superadmin can invite any applicant. Org admin/reviewer can only invite applicants of their org.
	if !isStaffOfOrg(claims, applicant.OrganizationID) {
		httpx.Error(w, http.StatusForbidden, "unauthorized to invite applicant of another organization")
		return
	}

	// Candidate must be approved for live cohort or completed
	if applicant.CurrentStage != model.StageApprovedForLive && applicant.CurrentStage != model.StageCompleted {
		httpx.Error(w, http.StatusBadRequest, "applicant must be in approved_for_live or completed stage to be invited to program room")
		return
	}

	updated, err := h.inviteToProgramRoom(r, applicantID, claims.UserID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to record program room invitation")
		return
	}

	var invitedAtStr string
	if updated.ProgramRoomInvitedAt != nil {
		invitedAtStr = updated.ProgramRoomInvitedAt.Format("2006-01-02 15:04:05")
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message":                 "Candidate successfully invited to Program Room",
		"id":                      updated.ID.String(),
		"program_room_invited_at": invitedAtStr,
	})
}

// ReinviteAIInterviewRequest lets an admin give a candidate a fresh AI interview take.
type ReinviteAIInterviewRequest struct {
	Reason   string `json:"reason,omitempty"`   // shown to the candidate in the email
	Deadline string `json:"deadline,omitempty"` // RFC 3339; the retake must start before it (default 7 days)
}

const maxRetakeDeadline = 90 * 24 * time.Hour

// ReinviteAIInterview handles POST /admin/applicants/{id}/reinvite-ai-interview.
// The previous take (transcript, score, video link) is archived, the same interview link is
// reset for a new take, and the candidate is emailed the invitation again.
func (h *AdminHandler) ReinviteAIInterview(w http.ResponseWriter, r *http.Request) {
	applicantID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid applicant id")
		return
	}
	claims, _ := middleware.GetUser(r.Context())
	if claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req ReinviteAIInterviewRequest
	if r.ContentLength > 0 {
		if err := httpx.Decode(w, r, &req); err != nil {
			httpx.Error(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	reason := strings.TrimSpace(req.Reason)
	if len([]rune(reason)) > 500 {
		httpx.Error(w, http.StatusBadRequest, "reason is too long")
		return
	}
	newExpiry := time.Now().Add(7 * 24 * time.Hour)
	if d := strings.TrimSpace(req.Deadline); d != "" {
		parsed, err := time.Parse(time.RFC3339, d)
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid deadline")
			return
		}
		if !parsed.After(time.Now().Add(time.Hour)) {
			httpx.Error(w, http.StatusBadRequest, "the deadline must be at least one hour from now")
			return
		}
		if parsed.After(time.Now().Add(maxRetakeDeadline)) {
			httpx.Error(w, http.StatusBadRequest, "the deadline can be at most 90 days from now")
			return
		}
		newExpiry = parsed
	}

	applicant, err := h.applicantRepo.GetByID(r.Context(), applicantID)
	if err != nil || applicant == nil {
		httpx.Error(w, http.StatusNotFound, "applicant not found")
		return
	}
	if claims.Role != model.RoleSuperadmin {
		if claims.OrganizationID == nil || applicant.OrganizationID != *claims.OrganizationID {
			httpx.Error(w, http.StatusForbidden, "unauthorized to manage applicants of another organization")
			return
		}
	}
	if applicant.CurrentStage == model.StageApprovedForLive || applicant.CurrentStage == model.StageCompleted {
		httpx.Error(w, http.StatusBadRequest, "this candidate is already accepted into the program")
		return
	}

	interview, err := h.aiInterviewRepo.GetByApplicantID(r.Context(), applicantID)
	if err != nil || interview == nil {
		httpx.Error(w, http.StatusBadRequest, "this candidate has not been invited to an AI interview yet")
		return
	}

	notStarted := interview.Status == model.AIInterviewInvited && interview.StartedAt == nil && len(interview.Transcript) == 0
	if notStarted {
		// Nothing to archive: just give them more time and resend the link
		if err := h.aiInterviewRepo.ExtendInvitation(r.Context(), interview.ID, newExpiry); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "failed to extend the interview invitation")
			return
		}
	} else if err := h.aiInterviewRepo.ArchiveAndReset(r.Context(), interview.ID, claims.UserID, reason, newExpiry); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to reset the AI interview")
		return
	}

	if applicant.CurrentStage != model.StageAIInterviewInvited {
		if err := h.applicantRepo.UpdateStage(r.Context(), applicantID, model.StageAIInterviewInvited); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "failed to update candidate stage")
			return
		}
	}

	emailSent := false
	if h.emailSvc != nil && applicant.Email != "" {
		progName := "KulKul Fellowship"
		if prog, err := h.programRepo.GetByID(r.Context(), applicant.ProgramID); err == nil && prog != nil {
			progName = prog.Name
		}
		trackName := ""
		if applicant.TrackID != nil {
			if tr, err := h.trackRepo.GetByID(r.Context(), *applicant.TrackID); err == nil && tr != nil {
				trackName = tr.Name
			}
		}
		interviewURL := fmt.Sprintf("%s/interview/%s", h.frontendURL, interview.InvitationToken)
		emailSent = h.emailSvc.SendAIInterviewReinvitationEmail(
			applicant.Email, applicant.FullName, progName, trackName, interviewURL, reason, newExpiry,
		) == nil
	}

	message := fmt.Sprintf("%s can take the AI interview again", applicant.FullName)
	if !notStarted {
		message += "; the previous attempt was kept in their history"
	}
	if emailSent {
		message += ". Invitation email sent."
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"message":    message,
		"email_sent": emailSent,
		"expires_at": newExpiry,
	})
}

// InviteProgramFellowRequest adds someone straight into a program as a fellow,
// without going through the application flow.
type InviteProgramFellowRequest struct {
	FullName string `json:"full_name"`
	Email    string `json:"email"`
	TrackID  string `json:"track_id,omitempty"`
}

// InviteProgramFellow adds a person (applicant or not) to a program as an approved fellow
// and invites them to the Program Room. They join by signing in with the invited email.
func (h *AdminHandler) InviteProgramFellow(w http.ResponseWriter, r *http.Request) {
	programID, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}

	claims, _ := middleware.GetUser(r.Context())
	if claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req InviteProgramFellowRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	fullName := strings.Join(strings.Fields(req.FullName), " ")
	emailAddr := strings.ToLower(strings.TrimSpace(req.Email))
	if fullName == "" {
		httpx.Error(w, http.StatusBadRequest, "full name is required")
		return
	}
	if parsed, err := mail.ParseAddress(emailAddr); err != nil || parsed.Address != emailAddr {
		httpx.Error(w, http.StatusBadRequest, "a valid email address is required")
		return
	}

	program, err := h.programRepo.GetByID(r.Context(), programID)
	if err != nil || program == nil {
		httpx.Error(w, http.StatusNotFound, "program not found")
		return
	}

	// Admins can only add fellows to their own organization's programs
	if claims.Role != model.RoleSuperadmin {
		if claims.OrganizationID == nil || program.OrganizationID != *claims.OrganizationID {
			httpx.Error(w, http.StatusForbidden, "unauthorized to add fellows to another organization's program")
			return
		}
	}

	var trackID *uuid.UUID
	if strings.TrimSpace(req.TrackID) != "" {
		parsed, err := uuid.Parse(strings.TrimSpace(req.TrackID))
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid track id")
			return
		}
		track, err := h.trackRepo.GetByID(r.Context(), parsed)
		if err != nil || track == nil || track.ProgramID != programID {
			httpx.Error(w, http.StatusBadRequest, "track does not belong to this program")
			return
		}
		trackID = &parsed
	}

	// Reuse the person's existing application in this program if there is one; otherwise create one
	applicant, err := h.applicantRepo.GetByProgramAndEmail(r.Context(), programID, emailAddr)
	alreadyMember := false
	switch {
	case err == nil:
		alreadyMember = applicant.ProgramRoomInvitedAt != nil
		if applicant.CurrentStage != model.StageApprovedForLive && applicant.CurrentStage != model.StageCompleted {
			if err := h.applicantRepo.UpdateStage(r.Context(), applicant.ID, model.StageApprovedForLive); err != nil {
				httpx.Error(w, http.StatusInternalServerError, "failed to approve fellow")
				return
			}
		}
	case errors.Is(err, repository.ErrApplicantNotFound):
		firstName, lastName := fullName, ""
		if i := strings.LastIndex(fullName, " "); i > 0 {
			firstName, lastName = fullName[:i], fullName[i+1:]
		}
		applicant, _, err = h.applicantRepo.CreateOrGet(r.Context(), &model.Applicant{
			OrganizationID: program.OrganizationID,
			ProgramID:      programID,
			TrackID:        trackID,
			Email:          emailAddr,
			FullName:       fullName,
			FirstName:      firstName,
			LastName:       lastName,
			ReferralSource: "Invited by admin",
			CurrentStage:   model.StageApprovedForLive,
		})
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "failed to add fellow")
			return
		}
	default:
		httpx.Error(w, http.StatusInternalServerError, "failed to check existing fellows")
		return
	}

	updated, err := h.inviteToProgramRoom(r, applicant.ID, claims.UserID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to record program room invitation")
		return
	}

	message := fmt.Sprintf("%s was added to %s and invited to the Program Room", updated.FullName, program.Name)
	if alreadyMember {
		message = fmt.Sprintf("%s is already in %s; the invitation email was sent again", updated.FullName, program.Name)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"message":        message,
		"id":             updated.ID.String(),
		"already_member": alreadyMember,
	})
}

func (h *AdminHandler) resolveOrgID(r *http.Request, claims *auth.Claims) (uuid.UUID, error) {
	ctx := r.Context()
	if claims != nil && claims.Role == model.RoleSuperadmin {
		// 1. If superadmin explicitly provided target org_id via query param or header
		targetOrgStr := strings.TrimSpace(r.URL.Query().Get("org_id"))
		if targetOrgStr == "" {
			targetOrgStr = strings.TrimSpace(r.URL.Query().Get("organization_id"))
		}
		if targetOrgStr == "" {
			targetOrgStr = strings.TrimSpace(r.FormValue("org_id"))
		}
		if targetOrgStr == "" {
			targetOrgStr = strings.TrimSpace(r.FormValue("organization_id"))
		}
		if targetOrgStr == "" {
			targetOrgStr = strings.TrimSpace(r.Header.Get("X-Organization-ID"))
		}
		if targetOrgStr != "" {
			if parsed, err := uuid.Parse(targetOrgStr); err == nil && parsed != uuid.Nil {
				if _, err := h.orgRepo.GetByID(ctx, parsed); err == nil {
					return parsed, nil
				}
			}
		}
		// 2. If claims has an org ID
		if claims.OrganizationID != nil && *claims.OrganizationID != uuid.Nil {
			if _, err := h.orgRepo.GetByID(ctx, *claims.OrganizationID); err == nil {
				return *claims.OrganizationID, nil
			}
		}
		// 3. Superadmin default: return primary seeded organization (or fallback to acme slug)
		primaryID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
		if org, err := h.orgRepo.GetByID(ctx, primaryID); err == nil && org != nil {
			return org.ID, nil
		}
		org, err := h.orgRepo.GetBySlug(ctx, "acme")
		if err == nil && org != nil && org.ID != uuid.Nil {
			return org.ID, nil
		}
		orgs, err := h.orgRepo.List(ctx, "")
		if err == nil && len(orgs) > 0 {
			return orgs[0].ID, nil
		}
		return uuid.MustParse("00000000-0000-0000-0000-000000000001"), nil
	}

	// Everyone else works only in their own organization, and it must still exist.
	if claims != nil && claims.OrganizationID != nil && *claims.OrganizationID != uuid.Nil {
		if _, err := h.orgRepo.GetByID(ctx, *claims.OrganizationID); err == nil {
			return *claims.OrganizationID, nil
		}
	}
	return uuid.Nil, errNoOrganization
}

// errNoOrganization: a non-superadmin caller has no organization, or it no longer exists.
var errNoOrganization = errors.New("your account is not linked to an organization")

// callerOrgID is resolveOrgID that answers 403 when the caller has no organization.
func (h *AdminHandler) callerOrgID(w http.ResponseWriter, r *http.Request, claims *auth.Claims) (uuid.UUID, bool) {
	orgID, err := h.resolveOrgID(r, claims)
	if err != nil || orgID == uuid.Nil {
		httpx.Error(w, http.StatusForbidden, errNoOrganization.Error())
		return uuid.Nil, false
	}
	return orgID, true
}

// loadApplicantForStaff loads an applicant for an admin screen: 404 when it doesn't exist or
// belongs to another organization.
func (h *AdminHandler) loadApplicantForStaff(w http.ResponseWriter, r *http.Request, applicantID uuid.UUID) (*model.Applicant, bool) {
	applicant, err := h.applicantRepo.GetByID(r.Context(), applicantID)
	if err != nil || applicant == nil {
		if err == nil || errors.Is(err, repository.ErrApplicantNotFound) {
			httpx.Error(w, http.StatusNotFound, "applicant not found")
			return nil, false
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to load applicant")
		return nil, false
	}
	if !requireStaffOfOrg(w, r, applicant.OrganizationID, "applicant") {
		return nil, false
	}
	return applicant, true
}

// loadTrackForStaff loads a track and its program: 404 when either doesn't exist or the program
// belongs to another organization.
func (h *AdminHandler) loadTrackForStaff(w http.ResponseWriter, r *http.Request, trackID uuid.UUID) (*model.Track, *model.Program, bool) {
	track, err := h.trackRepo.GetByID(r.Context(), trackID)
	if err != nil || track == nil {
		httpx.Error(w, http.StatusNotFound, "track not found")
		return nil, nil, false
	}
	program, err := h.programRepo.GetByID(r.Context(), track.ProgramID)
	if err != nil || program == nil {
		httpx.Error(w, http.StatusNotFound, "track not found")
		return nil, nil, false
	}
	if !requireStaffOfOrg(w, r, program.OrganizationID, "track") {
		return nil, nil, false
	}
	return track, program, true
}

// questionSetOrg returns the organization that owns a question set: its own organization, else
// its program's. ok is false for a set tied to neither.
func (h *AdminHandler) questionSetOrg(ctx context.Context, set *model.QuestionSet) (uuid.UUID, bool) {
	if set.OrganizationID != nil && *set.OrganizationID != uuid.Nil {
		return *set.OrganizationID, true
	}
	if set.ProgramID != nil && *set.ProgramID != uuid.Nil {
		if program, err := h.programRepo.GetByID(ctx, *set.ProgramID); err == nil && program != nil {
			return program.OrganizationID, true
		}
	}
	return uuid.Nil, false
}

// loadQuestionSetForStaff loads a question set: 404 when it doesn't exist or belongs to another
// organization. A set with no organization and no program is for superadmins only.
func (h *AdminHandler) loadQuestionSetForStaff(w http.ResponseWriter, r *http.Request, setID uuid.UUID) (*model.QuestionSet, bool) {
	set, err := h.questionSetRepo.GetByID(r.Context(), setID)
	if err != nil || set == nil {
		if err == nil || errors.Is(err, repository.ErrQuestionSetNotFound) {
			httpx.Error(w, http.StatusNotFound, "question set not found")
			return nil, false
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to fetch question set")
		return nil, false
	}
	orgID, owned := h.questionSetOrg(r.Context(), set)
	if !owned {
		claims, ok := middleware.GetUser(r.Context())
		if !ok || claims == nil {
			httpx.Error(w, http.StatusUnauthorized, "unauthorized")
			return nil, false
		}
		if claims.Role != model.RoleSuperadmin {
			httpx.Error(w, http.StatusNotFound, "question set not found")
			return nil, false
		}
		return set, true
	}
	if !requireStaffOfOrg(w, r, orgID, "question set") {
		return nil, false
	}
	return set, true
}

// requireQuestionSetInOrg checks that a question set picked in a request body (for a program or
// track of orgID) belongs to orgID. Superadmins may pick any set. It answers 404 when refusing.
func (h *AdminHandler) requireQuestionSetInOrg(w http.ResponseWriter, r *http.Request, setID *uuid.UUID, orgID uuid.UUID) bool {
	if setID == nil || *setID == uuid.Nil {
		return true
	}
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return false
	}
	if claims.Role == model.RoleSuperadmin {
		return true
	}
	if set, err := h.questionSetRepo.GetByID(r.Context(), *setID); err == nil && set != nil {
		if owner, owned := h.questionSetOrg(r.Context(), set); owned && owner == orgID {
			return true
		}
	}
	httpx.Error(w, http.StatusNotFound, "question set not found")
	return false
}

func (h *AdminHandler) ListPrograms(w http.ResponseWriter, r *http.Request) {
	claims, _ := middleware.GetUser(r.Context())

	targetOrgStr := strings.TrimSpace(r.URL.Query().Get("org_id"))
	if targetOrgStr == "" {
		targetOrgStr = strings.TrimSpace(r.URL.Query().Get("organization_id"))
	}

	var programs []model.Program
	var err error

	// If superadmin and no explicit org_id filter requested, list ALL programs across the system!
	if claims != nil && claims.Role == model.RoleSuperadmin && targetOrgStr == "" {
		programs, err = h.programRepo.ListAll(r.Context())
	} else {
		orgID, ok := h.callerOrgID(w, r, claims)
		if !ok {
			return
		}
		programs, err = h.programRepo.ListByOrg(r.Context(), orgID)
	}

	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to load programs")
		return
	}

	type ProgramWithTracks struct {
		model.Program
		Tracks []model.Track `json:"tracks"`
	}

	result := make([]ProgramWithTracks, 0, len(programs))
	for _, p := range programs {
		tracks, _ := h.trackRepo.ListByProgram(r.Context(), p.ID)
		result = append(result, ProgramWithTracks{
			Program: p,
			Tracks:  tracks,
		})
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"programs": result,
		"total":    len(result),
	})
}

type CreateProgramRequest struct {
	QuestionSetID            *uuid.UUID `json:"question_set_id,omitempty"`
	Slug                     string     `json:"slug"`
	Name                     string     `json:"name"`
	Description              string     `json:"description"`
	ImageURL                 string     `json:"image_url"`
	EnableMCQ                bool       `json:"enable_mcq"`
	LogicTestDurationMinutes int        `json:"logic_test_duration_minutes"`
	LogicTestPassingScore    int        `json:"logic_test_passing_score"`
	AllowRetake              bool       `json:"allow_retake"`
	EnableAIInterview        bool       `json:"enable_ai_interview"`
	AIInterviewInstructions  string     `json:"ai_interview_instructions"`
	AIInterviewQuestions     []string   `json:"ai_interview_questions"`
	OpenDate                 *time.Time `json:"open_date,omitempty"`
	EndDate                  *time.Time `json:"end_date,omitempty"`
	Status                   string     `json:"status,omitempty"`
}

func (h *AdminHandler) CreateProgram(w http.ResponseWriter, r *http.Request) {
	claims, _ := middleware.GetUser(r.Context())
	orgID, err := h.resolveOrgID(r, claims)
	if err != nil || orgID == uuid.Nil {
		httpx.Error(w, http.StatusForbidden, "organization context not found")
		return
	}

	var req CreateProgramRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	if strings.TrimSpace(req.Slug) == "" || strings.TrimSpace(req.Name) == "" {
		httpx.Error(w, http.StatusBadRequest, "slug and name are required")
		return
	}
	if !h.requireQuestionSetInOrg(w, r, req.QuestionSetID, orgID) {
		return
	}

	if req.LogicTestDurationMinutes <= 0 {
		req.LogicTestDurationMinutes = 30
	}
	if req.LogicTestPassingScore <= 0 || req.LogicTestPassingScore > 100 {
		req.LogicTestPassingScore = 70
	}
	if req.ImageURL == "" {
		req.ImageURL = "https://images.unsplash.com/photo-1522071820081-009f0129c71c?w=1200&auto=format&fit=crop&q=80"
	}

	status := "published"
	if strings.TrimSpace(req.Status) != "" {
		status = strings.TrimSpace(req.Status)
	}

	openDate := time.Now()
	if req.OpenDate != nil && !req.OpenDate.IsZero() {
		openDate = *req.OpenDate
	}

	endDate := time.Now().Add(180 * 24 * time.Hour)
	if req.EndDate != nil && !req.EndDate.IsZero() {
		endDate = *req.EndDate
	}

	p := &model.Program{
		ID:                       uuid.New(),
		OrganizationID:           orgID,
		QuestionSetID:            req.QuestionSetID,
		Slug:                     strings.ToLower(strings.TrimSpace(req.Slug)),
		Name:                     req.Name,
		Description:              req.Description,
		ImageURL:                 req.ImageURL,
		OpenDate:                 openDate,
		EndDate:                  endDate,
		EnableMCQ:                req.EnableMCQ,
		LogicTestDurationMinutes: req.LogicTestDurationMinutes,
		LogicTestPassingScore:    req.LogicTestPassingScore,
		AllowRetake:              req.AllowRetake,
		EnableAIInterview:        req.EnableAIInterview,
		AIInterviewInstructions:  req.AIInterviewInstructions,
		AIInterviewQuestions:     req.AIInterviewQuestions,
		Status:                   status,
	}

	created, err := h.programRepo.Create(r.Context(), p)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, fmt.Sprintf("failed to create program: %v", err))
		return
	}

	httpx.JSON(w, http.StatusCreated, created)
}

func (h *AdminHandler) DeleteProgram(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	programID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}

	claims, _ := middleware.GetUser(r.Context())
	if claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	prog, err := h.programRepo.GetByID(r.Context(), programID)
	if err != nil {
		if errors.Is(err, repository.ErrProgramNotFound) {
			httpx.Error(w, http.StatusNotFound, "program not found")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to check program")
		return
	}

	// Superadmin can delete any program across the system. Org admin can delete their org's programs.
	if !isStaffOfOrg(claims, prog.OrganizationID) {
		httpx.Error(w, http.StatusForbidden, "unauthorized to delete program of another organization")
		return
	}

	if err := h.programRepo.Delete(r.Context(), programID, prog.OrganizationID); err != nil {
		if errors.Is(err, repository.ErrProgramNotFound) {
			httpx.Error(w, http.StatusNotFound, "program not found")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, fmt.Sprintf("failed to delete program: %v", err))
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message": "program deleted successfully",
		"id":      programID.String(),
	})
}

type UpdateProgramDetailsRequest struct {
	Slug                     string     `json:"slug"`
	Name                     string     `json:"name"`
	Description              string     `json:"description"`
	ImageURL                 string     `json:"image_url"`
	OpenDate                 *time.Time `json:"open_date,omitempty"`
	EndDate                  *time.Time `json:"end_date,omitempty"`
	Status                   string     `json:"status,omitempty"`
	QuestionSetID            *uuid.UUID `json:"question_set_id,omitempty"`
	EnableMCQ                *bool      `json:"enable_mcq,omitempty"`
	LogicTestDurationMinutes *int       `json:"logic_test_duration_minutes,omitempty"`
	LogicTestPassingScore    *int       `json:"logic_test_passing_score,omitempty"`
}

func (h *AdminHandler) UpdateProgramDetails(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	program, ok := loadProgramForStaff(w, r, h.programRepo, id)
	if !ok {
		return
	}

	var req UpdateProgramDetailsRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	trimmedName := strings.TrimSpace(req.Name)
	if trimmedName == "" {
		httpx.Error(w, http.StatusBadRequest, "program name cannot be empty")
		return
	}
	if !h.requireQuestionSetInOrg(w, r, req.QuestionSetID, program.OrganizationID) {
		return
	}

	updated, err := h.programRepo.UpdateDetails(
		r.Context(),
		id,
		strings.TrimSpace(req.Slug),
		trimmedName,
		strings.TrimSpace(req.Description),
		strings.TrimSpace(req.ImageURL),
		req.OpenDate,
		req.EndDate,
		strings.TrimSpace(req.Status),
	)
	if err != nil {
		if errors.Is(err, repository.ErrProgramNotFound) {
			httpx.Error(w, http.StatusNotFound, "program not found")
			return
		}
		if strings.Contains(err.Error(), "already in use") {
			httpx.JSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		httpx.Error(w, http.StatusInternalServerError, fmt.Sprintf("failed to update program details: %v", err))
		return
	}

	if req.EnableMCQ != nil || req.QuestionSetID != nil || req.LogicTestDurationMinutes != nil || req.LogicTestPassingScore != nil {
		duration := 30
		if req.LogicTestDurationMinutes != nil && *req.LogicTestDurationMinutes > 0 {
			duration = *req.LogicTestDurationMinutes
		} else if updated.LogicTestDurationMinutes > 0 {
			duration = updated.LogicTestDurationMinutes
		}

		passingScore := 70
		if req.LogicTestPassingScore != nil && *req.LogicTestPassingScore > 0 {
			passingScore = *req.LogicTestPassingScore
		} else if updated.LogicTestPassingScore > 0 {
			passingScore = updated.LogicTestPassingScore
		}

		enableMCQ := updated.EnableMCQ
		if req.EnableMCQ != nil {
			enableMCQ = *req.EnableMCQ
		}

		qSetID := updated.QuestionSetID
		if req.QuestionSetID != nil {
			qSetID = req.QuestionSetID
		}

		_, _ = h.programRepo.UpdateConfig(r.Context(), id, duration, passingScore, updated.AllowRetake)
		if updated.AIInterviewRubric != nil {
			if up, err := h.programRepo.UpdatePipelineWithRubric(r.Context(), id, qSetID, enableMCQ, updated.EnableAIInterview, updated.AIInterviewInstructions, updated.AIInterviewQuestions, updated.AIInterviewRubric); err == nil && up != nil {
				updated = up
			}
		} else {
			if up, err := h.programRepo.UpdatePipeline(r.Context(), id, qSetID, enableMCQ, updated.EnableAIInterview, updated.AIInterviewInstructions, updated.AIInterviewQuestions); err == nil && up != nil {
				updated = up
			}
		}
	}

	httpx.JSON(w, http.StatusOK, updated)
}

type UpdatePipelineConfigRequest struct {
	QuestionSetID            *uuid.UUID               `json:"question_set_id,omitempty"`
	EnableMCQ                bool                     `json:"enable_mcq"`
	LogicTestDurationMinutes int                      `json:"logic_test_duration_minutes"`
	LogicTestPassingScore    int                      `json:"logic_test_passing_score"`
	AllowRetake              bool                     `json:"allow_retake"`
	EnableAIInterview        bool                     `json:"enable_ai_interview"`
	AIInterviewInstructions  string                   `json:"ai_interview_instructions"`
	AIInterviewQuestions     []string                 `json:"ai_interview_questions"`
	AIInterviewRubric        *model.AIInterviewRubric `json:"ai_interview_rubric,omitempty"`
	CandidateFlow            []string                 `json:"candidate_flow,omitempty"`
	Flow                     []string                 `json:"flow,omitempty"`
}

func (h *AdminHandler) UpdatePipelineConfig(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	program, ok := loadProgramForStaff(w, r, h.programRepo, id)
	if !ok {
		return
	}

	var req UpdatePipelineConfigRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	if len(req.CandidateFlow) == 0 && len(req.Flow) > 0 {
		req.CandidateFlow = req.Flow
	}

	if req.LogicTestDurationMinutes <= 0 {
		req.LogicTestDurationMinutes = 30
	}
	if req.LogicTestPassingScore <= 0 || req.LogicTestPassingScore > 100 {
		req.LogicTestPassingScore = 70
	}
	if !h.requireQuestionSetInOrg(w, r, req.QuestionSetID, program.OrganizationID) {
		return
	}

	// 1. Update basic duration and passing score
	_, _ = h.programRepo.UpdateConfig(r.Context(), id, req.LogicTestDurationMinutes, req.LogicTestPassingScore, req.AllowRetake)

	// Fetch existing program to avoid wiping existing instructions or rubric if not provided
	existing, _ := h.programRepo.GetByID(r.Context(), id)
	instructions := req.AIInterviewInstructions
	if instructions == "" && existing != nil {
		instructions = existing.AIInterviewInstructions
	}
	questions := req.AIInterviewQuestions
	if len(questions) == 0 && existing != nil && len(existing.AIInterviewQuestions) > 0 {
		questions = existing.AIInterviewQuestions
	}
	rubric := req.AIInterviewRubric
	if rubric == nil && existing != nil {
		rubric = existing.AIInterviewRubric
	}

	// 2. Update pipeline toggles, questions and rubric
	var updated *model.Program
	if rubric != nil {
		updated, err = h.programRepo.UpdatePipelineWithRubric(r.Context(), id, req.QuestionSetID, req.EnableMCQ, req.EnableAIInterview, instructions, questions, rubric)
	} else {
		updated, err = h.programRepo.UpdatePipeline(r.Context(), id, req.QuestionSetID, req.EnableMCQ, req.EnableAIInterview, instructions, questions)
	}
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to update pipeline config")
		return
	}

	if len(req.CandidateFlow) > 0 {
		if flowUpdated, err := h.programRepo.UpdateCandidateFlow(r.Context(), id, req.CandidateFlow); err == nil && flowUpdated != nil {
			updated = flowUpdated
		}
	}

	httpx.JSON(w, http.StatusOK, updated)
}

func (h *AdminHandler) UpdateProgramRubric(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	if _, ok := loadProgramForStaff(w, r, h.programRepo, id); !ok {
		return
	}

	var req model.AIInterviewRubric
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	updated, err := h.programRepo.UpdateRubric(r.Context(), id, &req)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to update program rubric")
		return
	}

	httpx.JSON(w, http.StatusOK, updated)
}

type UpdateCandidateFlowRequest struct {
	CandidateFlow []string `json:"candidate_flow"`
	Flow          []string `json:"flow"`
}

func (h *AdminHandler) UpdateCandidateFlow(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	if _, ok := loadProgramForStaff(w, r, h.programRepo, id); !ok {
		return
	}

	var req UpdateCandidateFlowRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	if len(req.CandidateFlow) == 0 && len(req.Flow) > 0 {
		req.CandidateFlow = req.Flow
	}

	if len(req.CandidateFlow) == 0 {
		httpx.Error(w, http.StatusBadRequest, "candidate_flow cannot be empty")
		return
	}

	updated, err := h.programRepo.UpdateCandidateFlow(r.Context(), id, req.CandidateFlow)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to update candidate flow")
		return
	}

	httpx.JSON(w, http.StatusOK, updated)
}

type UpdateProgramStagesRequest struct {
	Stages        []model.ApplicationStageItem `json:"stages"`
	CandidateFlow []string                     `json:"candidate_flow,omitempty"`
	Flow          []string                     `json:"flow,omitempty"`
}

func (h *AdminHandler) UpdateProgramStages(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	if _, ok := loadProgramForStaff(w, r, h.programRepo, id); !ok {
		return
	}

	var req UpdateProgramStagesRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	if len(req.CandidateFlow) == 0 && len(req.Flow) > 0 {
		req.CandidateFlow = req.Flow
	}

	var updated *model.Program
	if len(req.CandidateFlow) > 0 {
		updated, _ = h.programRepo.UpdateCandidateFlow(r.Context(), id, req.CandidateFlow)
	}

	if len(req.Stages) > 0 {
		var err error
		updated, err = h.programRepo.UpdateStages(r.Context(), id, req.Stages)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "failed to update application stages")
			return
		}
	} else if updated == nil {
		var err error
		updated, err = h.programRepo.GetByID(r.Context(), id)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "failed to load updated program")
			return
		}
	}

	httpx.JSON(w, http.StatusOK, updated)
}

func (h *AdminHandler) UpdateProgramFormSchema(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	if _, ok := loadProgramForStaff(w, r, h.programRepo, id); !ok {
		return
	}

	var req model.ApplicationFormSchema
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	updated, err := h.programRepo.UpdateFormSchema(r.Context(), id, &req)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to update application form schema")
		return
	}

	httpx.JSON(w, http.StatusOK, updated)
}

// --------------------------------------------------------------------------------
// Program Email Templates Endpoints
// --------------------------------------------------------------------------------

// GetProgramEmailTemplates returns email templates for a program, defaulting if unconfigured
func (h *AdminHandler) GetProgramEmailTemplates(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	if _, ok := loadProgramForStaff(w, r, h.programRepo, id); !ok {
		return
	}

	prog, err := h.programRepo.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, repository.ErrProgramNotFound) {
			httpx.Error(w, http.StatusNotFound, "program not found")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to fetch program")
		return
	}

	templates := prog.EmailTemplates
	if templates == nil {
		templates = model.DefaultProgramEmailTemplates(prog.Name)
	}

	httpx.JSON(w, http.StatusOK, templates)
}

// UpdateProgramEmailTemplates updates email templates configuration for a program
func (h *AdminHandler) UpdateProgramEmailTemplates(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	if _, ok := loadProgramForStaff(w, r, h.programRepo, id); !ok {
		return
	}

	var req model.ProgramEmailTemplates
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	updated, err := h.programRepo.UpdateEmailTemplates(r.Context(), id, &req)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to update program email templates")
		return
	}

	httpx.JSON(w, http.StatusOK, updated.EmailTemplates)
}

type SendTestProgramEmailRequest struct {
	Type           string                    `json:"type"`
	RecipientEmail string                    `json:"recipient_email"`
	Template       model.EmailTemplateConfig `json:"template"`
}

// SendTestProgramEmail sends a test email to the specified recipient using the provided template configuration
func (h *AdminHandler) SendTestProgramEmail(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	id, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	if _, ok := loadProgramForStaff(w, r, h.programRepo, id); !ok {
		return
	}

	var req SendTestProgramEmailRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	recipient := strings.TrimSpace(req.RecipientEmail)
	if recipient == "" {
		httpx.Error(w, http.StatusBadRequest, "recipient_email is required")
		return
	}

	prog, err := h.programRepo.GetByID(r.Context(), id)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to fetch program")
		return
	}

	testLink := fmt.Sprintf("%s/test/sample-preview-token", h.frontendURL)
	actionURL := testLink
	if req.Type == "ai_interview_invitation" {
		actionURL = fmt.Sprintf("%s/interview/sample-preview-token", h.frontendURL)
	} else if req.Type == "final_interview" {
		actionURL = fmt.Sprintf("%s/candidate/dashboard", h.frontendURL)
	} else if req.Type == "test_result_passed" || req.Type == "test_result_failed" {
		actionURL = fmt.Sprintf("%s/result/sample-preview-token", h.frontendURL)
	}

	vars := map[string]string{
		"candidate_name":   "Alex Mercer (Preview)",
		"program_name":     prog.Name,
		"track_name":       "Full Stack Engineering",
		"test_link":        testLink,
		"action_url":       actionURL,
		"interview_link":   actionURL,
		"dashboard_url":    actionURL,
		"duration_minutes": "45",
		"passing_score":    "70",
		"score":            "85",
		"next_step":        "AI Video Screening",
		"expires_at":       time.Now().Add(7 * 24 * time.Hour).Format("Monday, January 2, 2006 at 15:04 MST"),
		"notes":            "Excellent problem-solving skills demonstrated in technical assessment.",
	}

	if h.emailSvc != nil {
		_ = h.emailSvc.SendCustomEmail(recipient, &req.Template, vars, actionURL)
	}

	httpx.JSON(w, http.StatusOK, map[string]string{
		"message": fmt.Sprintf("Test email sent to %s", recipient),
	})
}

// --------------------------------------------------------------------------------
// Program Mentor Management Endpoints
// --------------------------------------------------------------------------------

type AssignMentorRequest struct {
	UserID    string `json:"user_id"`
	RoleTitle string `json:"role_title,omitempty"`
	Bio       string `json:"bio,omitempty"`
}

func (h *AdminHandler) ListProgramMentors(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	programID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	if _, ok := loadProgramForStaff(w, r, h.programRepo, programID); !ok {
		return
	}

	if h.mentorRepo == nil {
		httpx.JSON(w, http.StatusOK, map[string]any{"mentors": []*model.ProgramMentor{}})
		return
	}

	mentors, err := h.mentorRepo.ListMentorsByProgram(r.Context(), programID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to list program mentors: "+err.Error())
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"mentors": mentors,
		"total":   len(mentors),
	})
}

func (h *AdminHandler) AssignProgramMentor(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	programID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	program, ok := loadProgramForStaff(w, r, h.programRepo, programID)
	if !ok {
		return
	}

	var req AssignMentorRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		return
	}

	userID, err := uuid.Parse(req.UserID)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid user id")
		return
	}

	// Verify user exists. Only superadmins may make someone outside the program's organization its mentor.
	targetUser, err := h.userRepo.GetByID(r.Context(), userID)
	if err != nil || targetUser == nil {
		httpx.Error(w, http.StatusNotFound, "user not found")
		return
	}
	if claims, _ := middleware.GetUser(r.Context()); claims == nil || claims.Role != model.RoleSuperadmin {
		if targetUser.OrganizationID == nil || *targetUser.OrganizationID != program.OrganizationID {
			httpx.Error(w, http.StatusNotFound, "user not found")
			return
		}
	}

	if h.mentorRepo == nil {
		httpx.Error(w, http.StatusInternalServerError, "mentor repository not configured")
		return
	}

	assigned, err := h.mentorRepo.AssignMentor(r.Context(), programID, userID, req.RoleTitle, req.Bio)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to assign mentor: "+err.Error())
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message": "Mentor assigned to program successfully",
		"mentor":  assigned,
	})
}

func (h *AdminHandler) RemoveProgramMentor(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	programID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	if _, ok := loadProgramForStaff(w, r, h.programRepo, programID); !ok {
		return
	}

	userIDStr := chi.URLParam(r, "userId")
	userID, err := uuid.Parse(userIDStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid user id")
		return
	}

	if h.mentorRepo == nil {
		httpx.Error(w, http.StatusInternalServerError, "mentor repository not configured")
		return
	}

	if err := h.mentorRepo.RemoveMentor(r.Context(), programID, userID); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to remove mentor: "+err.Error())
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]string{
		"message": "Mentor removed from program successfully",
	})
}

// --------------------------------------------------------------------------------
// Track Management Endpoints
// --------------------------------------------------------------------------------

func (h *AdminHandler) ListProgramTracks(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	programID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	if _, ok := loadProgramForStaff(w, r, h.programRepo, programID); !ok {
		return
	}

	tracks, err := h.trackRepo.ListByProgram(r.Context(), programID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to load tracks")
		return
	}

	type TrackWithCount struct {
		model.Track
		QuestionCount int `json:"question_count"`
	}

	res := make([]TrackWithCount, 0, len(tracks))
	for _, t := range tracks {
		questions, _ := h.mcqRepo.ListByTrack(r.Context(), t.ID)
		res = append(res, TrackWithCount{
			Track:         t,
			QuestionCount: len(questions),
		})
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"tracks": res,
		"total":  len(res),
	})
}

type CreateTrackRequest struct {
	QuestionSetID            *string                  `json:"question_set_id,omitempty"`
	Slug                     string                   `json:"slug"`
	Name                     string                   `json:"name"`
	Description              string                   `json:"description"`
	EnableMCQ                bool                     `json:"enable_mcq"`
	LogicTestDurationMinutes int                      `json:"logic_test_duration_minutes"`
	LogicTestPassingScore    int                      `json:"logic_test_passing_score"`
	AllowRetake              bool                     `json:"allow_retake"`
	EnableAIInterview        bool                     `json:"enable_ai_interview"`
	AIInterviewInstructions  string                   `json:"ai_interview_instructions"`
	AIInterviewQuestions     []string                 `json:"ai_interview_questions"`
	AIInterviewRubric        *model.AIInterviewRubric `json:"ai_interview_rubric,omitempty"`
}

func (h *AdminHandler) CreateProgramTrack(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	programID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	program, ok := loadProgramForStaff(w, r, h.programRepo, programID)
	if !ok {
		return
	}

	var req CreateTrackRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	slug := strings.ToLower(strings.TrimSpace(req.Slug))
	name := strings.TrimSpace(req.Name)
	if slug == "" || name == "" {
		httpx.Error(w, http.StatusBadRequest, "track slug and name are required")
		return
	}

	if req.LogicTestDurationMinutes <= 0 {
		req.LogicTestDurationMinutes = 35
	}
	if req.LogicTestPassingScore <= 0 || req.LogicTestPassingScore > 100 {
		req.LogicTestPassingScore = 70
	}

	var qSetUUID *uuid.UUID
	if req.QuestionSetID != nil && *req.QuestionSetID != "" {
		if parsed, err := uuid.Parse(*req.QuestionSetID); err == nil && parsed != uuid.Nil {
			qSetUUID = &parsed
		}
	}
	if !h.requireQuestionSetInOrg(w, r, qSetUUID, program.OrganizationID) {
		return
	}

	track := &model.Track{
		ID:                       uuid.New(),
		ProgramID:                programID,
		QuestionSetID:            qSetUUID,
		Slug:                     slug,
		Name:                     name,
		Description:              req.Description,
		EnableMCQ:                req.EnableMCQ,
		LogicTestDurationMinutes: req.LogicTestDurationMinutes,
		LogicTestPassingScore:    req.LogicTestPassingScore,
		AllowRetake:              req.AllowRetake,
		EnableAIInterview:        req.EnableAIInterview,
		AIInterviewInstructions:  req.AIInterviewInstructions,
		AIInterviewQuestions:     req.AIInterviewQuestions,
		AIInterviewRubric:        req.AIInterviewRubric,
	}

	created, err := h.trackRepo.Create(r.Context(), track)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to create track")
		return
	}

	httpx.JSON(w, http.StatusCreated, created)
}

func (h *AdminHandler) UpdateTrack(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	trackID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid track id")
		return
	}
	_, program, ok := h.loadTrackForStaff(w, r, trackID)
	if !ok {
		return
	}

	var req CreateTrackRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	if req.LogicTestDurationMinutes <= 0 {
		req.LogicTestDurationMinutes = 35
	}
	if req.LogicTestPassingScore <= 0 || req.LogicTestPassingScore > 100 {
		req.LogicTestPassingScore = 70
	}

	var qSetUUID *uuid.UUID
	if req.QuestionSetID != nil && *req.QuestionSetID != "" {
		if parsed, err := uuid.Parse(*req.QuestionSetID); err == nil && parsed != uuid.Nil {
			qSetUUID = &parsed
		}
	}
	if !h.requireQuestionSetInOrg(w, r, qSetUUID, program.OrganizationID) {
		return
	}

	track := &model.Track{
		ID:                       trackID,
		QuestionSetID:            qSetUUID,
		Name:                     req.Name,
		Description:              req.Description,
		EnableMCQ:                req.EnableMCQ,
		LogicTestDurationMinutes: req.LogicTestDurationMinutes,
		LogicTestPassingScore:    req.LogicTestPassingScore,
		AllowRetake:              req.AllowRetake,
		EnableAIInterview:        req.EnableAIInterview,
		AIInterviewInstructions:  req.AIInterviewInstructions,
		AIInterviewQuestions:     req.AIInterviewQuestions,
		AIInterviewRubric:        req.AIInterviewRubric,
	}

	updated, err := h.trackRepo.Update(r.Context(), track)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to update track")
		return
	}

	httpx.JSON(w, http.StatusOK, updated)
}

func (h *AdminHandler) UpdateTrackRubric(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	trackID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid track id")
		return
	}
	if _, _, ok := h.loadTrackForStaff(w, r, trackID); !ok {
		return
	}

	var req model.AIInterviewRubric
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	updated, err := h.trackRepo.UpdateRubric(r.Context(), trackID, &req)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to update track rubric")
		return
	}

	httpx.JSON(w, http.StatusOK, updated)
}

func (h *AdminHandler) DeleteTrack(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	trackID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid track id")
		return
	}
	if _, _, ok := h.loadTrackForStaff(w, r, trackID); !ok {
		return
	}

	if err := h.trackRepo.Delete(r.Context(), trackID); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to delete track")
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{"message": "Track deleted successfully"})
}

func (h *AdminHandler) ListTrackQuestions(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	trackID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid track id")
		return
	}
	if _, _, ok := h.loadTrackForStaff(w, r, trackID); !ok {
		return
	}

	questions, err := h.mcqRepo.ListByTrack(r.Context(), trackID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to load track questions")
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"questions": questions,
		"total":     len(questions),
	})
}

func (h *AdminHandler) SaveTrackQuestions(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	trackID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid track id")
		return
	}

	track, _, ok := h.loadTrackForStaff(w, r, trackID)
	if !ok {
		return
	}

	var req SaveQuestionsRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	saved, err := h.mcqRepo.ReplaceTrackQuestions(r.Context(), track.ProgramID, trackID, req.Questions)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to save track questions")
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message":   "Track question bank updated successfully",
		"questions": saved,
		"total":     len(saved),
	})
}

// --------------------------------------------------------------------------------
// Program Question Builder (Google Form Style Questions)
// --------------------------------------------------------------------------------

func (h *AdminHandler) ListProgramQuestions(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	programID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	if _, ok := loadProgramForStaff(w, r, h.programRepo, programID); !ok {
		return
	}

	questions, err := h.mcqRepo.ListByProgram(r.Context(), programID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to load questions")
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"questions": questions,
		"total":     len(questions),
	})
}

type SaveQuestionsRequest struct {
	Questions []model.MCQQuestion `json:"questions"`
}

func (h *AdminHandler) SaveProgramQuestions(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	programID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid program id")
		return
	}
	if _, ok := loadProgramForStaff(w, r, h.programRepo, programID); !ok {
		return
	}

	var req SaveQuestionsRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	saved, err := h.mcqRepo.ReplaceProgramQuestions(r.Context(), programID, req.Questions)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to save questions")
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message":   "Question bank updated successfully",
		"questions": saved,
		"total":     len(saved),
	})
}

// --------------------------------------------------------------------------------
// Superadmin Company Approvals Workflow
// --------------------------------------------------------------------------------

func (h *AdminHandler) ListCompanies(w http.ResponseWriter, r *http.Request) {
	statusFilter := r.URL.Query().Get("status")
	orgs, err := h.orgRepo.List(r.Context(), statusFilter)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to list companies")
		return
	}

	page, paged := httpx.ParsePage(r)
	if !paged {
		httpx.JSON(w, http.StatusOK, map[string]any{
			"companies": orgs,
			"total":     len(orgs),
		})
		return
	}

	// Status counts ignore the status tab and search, so the tiles and tabs stay put.
	all := orgs
	if statusFilter != "" {
		if all, err = h.orgRepo.List(r.Context(), ""); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "failed to list companies")
			return
		}
	}
	counts := map[string]int{"all": len(all)}
	for _, o := range all {
		counts[string(o.Status)]++
	}

	q := httpx.SearchQuery(r)
	matched := make([]model.Organization, 0, len(orgs))
	for _, o := range orgs {
		if httpx.Matches(q, o.Name, o.Slug, o.ContactEmail) {
			matched = append(matched, o)
		}
	}
	resp := map[string]any{
		"companies":     httpx.Slice(matched, page),
		"status_counts": counts,
	}
	httpx.AddPageMeta(resp, page, len(matched))
	httpx.JSON(w, http.StatusOK, resp)
}

func (h *AdminHandler) ApproveCompany(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	orgID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid company id")
		return
	}

	updated, err := h.orgRepo.UpdateStatus(r.Context(), orgID, model.OrgStatusApproved)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to approve company")
		return
	}

	if h.emailSvc != nil && updated != nil && updated.ContactEmail != "" {
		loginURL := fmt.Sprintf("%s/admin/login", h.frontendURL)
		_ = h.emailSvc.SendCompanyApprovedEmail(
			updated.ContactEmail,
			updated.Name,
			updated.Name,
			loginURL,
		)
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message": "Company approved successfully",
		"company": updated,
	})
}

func (h *AdminHandler) RejectCompany(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	orgID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid company id")
		return
	}

	updated, err := h.orgRepo.UpdateStatus(r.Context(), orgID, model.OrgStatusRejected)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to reject company")
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message": "Company application rejected",
		"company": updated,
	})
}

// --------------------------------------------------------------------------------
// Superadmin: User Access Lookup & Repair (generic, no hardcoded accounts)
// --------------------------------------------------------------------------------

func (h *AdminHandler) LookupUser(w http.ResponseWriter, r *http.Request) {
	email := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("email")))
	if email == "" {
		httpx.Error(w, http.StatusBadRequest, "email query parameter is required")
		return
	}

	u, err := h.userRepo.GetByEmail(r.Context(), email)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "user not found")
		return
	}

	var org *model.Organization
	if u.OrganizationID != nil {
		org, _ = h.orgRepo.GetByID(r.Context(), *u.OrganizationID)
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"user":         publicUserPayload(u),
		"organization": org,
	})
}

type RelinkUserRequest struct {
	Email   string `json:"email"`
	OrgSlug string `json:"org_slug"`
}

func (h *AdminHandler) RelinkUser(w http.ResponseWriter, r *http.Request) {
	var req RelinkUserRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	email := strings.ToLower(strings.TrimSpace(req.Email))
	slug := strings.ToLower(strings.TrimSpace(req.OrgSlug))
	if email == "" || slug == "" {
		httpx.Error(w, http.StatusBadRequest, "email and org_slug are required")
		return
	}

	u, err := h.userRepo.GetByEmail(r.Context(), email)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "user not found")
		return
	}

	org, err := h.orgRepo.GetBySlug(r.Context(), slug)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "company not found")
		return
	}

	if err := h.userRepo.UpdateOrgAndRole(r.Context(), u.ID, &org.ID, "org_admin", ""); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to relink user account")
		return
	}
	u.OrganizationID = &org.ID
	u.Role = "org_admin"

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message":      "User relinked as company admin. They must log out and log in again for the new role to take effect.",
		"user":         publicUserPayload(u),
		"organization": org,
	})
}

func publicUserPayload(u *model.User) map[string]any {
	if u == nil {
		return nil
	}
	var orgID *string
	if u.OrganizationID != nil {
		s := u.OrganizationID.String()
		orgID = &s
	}
	return map[string]any{
		"id":              u.ID.String(),
		"email":           u.Email,
		"name":            u.Name,
		"role":            u.Role,
		"organization_id": orgID,
		"created_at":      u.CreatedAt,
		"updated_at":      u.UpdatedAt,
	}
}

// --------------------------------------------------------------------------------
// Question Sets / Question Banks Multi-Set System
// --------------------------------------------------------------------------------

type CreateQuestionSetRequest struct {
	OrganizationID  *string             `json:"organization_id,omitempty"`
	ProgramID       *string             `json:"program_id,omitempty"`
	Name            string              `json:"name"`
	Description     string              `json:"description,omitempty"`
	Category        string              `json:"category"`
	DurationMinutes int                 `json:"duration_minutes"`
	PassingScore    int                 `json:"passing_score"`
	Questions       []model.MCQQuestion `json:"questions,omitempty"`
}

type UpdateQuestionSetRequest struct {
	Name            string              `json:"name"`
	Description     string              `json:"description,omitempty"`
	Category        string              `json:"category"`
	DurationMinutes int                 `json:"duration_minutes"`
	PassingScore    int                 `json:"passing_score"`
	Questions       []model.MCQQuestion `json:"questions,omitempty"`
}

func (h *AdminHandler) ListQuestionSets(w http.ResponseWriter, r *http.Request) {
	var progUUID *uuid.UUID
	if progIDStr := r.URL.Query().Get("program_id"); progIDStr != "" {
		if parsed, err := uuid.Parse(progIDStr); err == nil {
			progUUID = &parsed
		}
	}

	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var orgUUID *uuid.UUID
	if claims.Role != model.RoleSuperadmin {
		// Everyone else sees only their own organization's sets
		orgID, ok := h.callerOrgID(w, r, claims)
		if !ok {
			return
		}
		orgUUID = &orgID
	} else {
		orgUUID = claims.OrganizationID
		// For superadmin, allow filtering by ?org_id= or ?organization_id=
		if queryOrg := r.URL.Query().Get("org_id"); queryOrg != "" {
			if parsed, err := uuid.Parse(queryOrg); err == nil {
				orgUUID = &parsed
			}
		} else if queryOrg := r.URL.Query().Get("organization_id"); queryOrg != "" {
			if parsed, err := uuid.Parse(queryOrg); err == nil {
				orgUUID = &parsed
			}
		}
	}

	sets, err := h.questionSetRepo.List(r.Context(), progUUID, orgUUID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to list question sets")
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"question_sets": sets,
		"total":         len(sets),
	})
}

func (h *AdminHandler) GetQuestionSet(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	setID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid question set id")
		return
	}

	set, ok := h.loadQuestionSetForStaff(w, r, setID)
	if !ok {
		return
	}

	httpx.JSON(w, http.StatusOK, set)
}

func (h *AdminHandler) CreateQuestionSet(w http.ResponseWriter, r *http.Request) {
	var req CreateQuestionSetRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		httpx.Error(w, http.StatusBadRequest, "question set name is required")
		return
	}

	var progUUID *uuid.UUID
	if req.ProgramID != nil && *req.ProgramID != "" {
		if parsed, err := uuid.Parse(*req.ProgramID); err == nil {
			progUUID = &parsed
		}
	}

	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var orgUUID *uuid.UUID
	if claims.Role == model.RoleSuperadmin {
		// A superadmin may create the set in any organization
		if req.OrganizationID != nil && strings.TrimSpace(*req.OrganizationID) != "" {
			if parsed, err := uuid.Parse(strings.TrimSpace(*req.OrganizationID)); err == nil && parsed != uuid.Nil {
				if _, err := h.orgRepo.GetByID(r.Context(), parsed); err == nil {
					orgUUID = &parsed
				}
			}
		}
		if orgUUID == nil {
			if queryOrg := r.URL.Query().Get("org_id"); queryOrg != "" {
				if parsed, err := uuid.Parse(queryOrg); err == nil && parsed != uuid.Nil {
					if _, err := h.orgRepo.GetByID(r.Context(), parsed); err == nil {
						orgUUID = &parsed
					}
				}
			}
		}
	}
	if orgUUID == nil {
		// Everyone else creates sets only in their own organization
		resolved, ok := h.callerOrgID(w, r, claims)
		if !ok {
			return
		}
		orgUUID = &resolved
	}
	if progUUID != nil && claims.Role != model.RoleSuperadmin {
		program, err := h.programRepo.GetByID(r.Context(), *progUUID)
		if err != nil || program == nil || program.OrganizationID != *orgUUID {
			httpx.Error(w, http.StatusNotFound, "program not found")
			return
		}
	}

	cat := strings.TrimSpace(req.Category)
	if cat == "" {
		cat = "General Logic"
	}
	dur := req.DurationMinutes
	if dur <= 0 {
		dur = 30
	}
	pass := req.PassingScore
	if pass <= 0 || pass > 100 {
		pass = 70
	}

	qs := &model.QuestionSet{
		ID:              uuid.New(),
		OrganizationID:  orgUUID,
		ProgramID:       progUUID,
		Name:            name,
		Description:     req.Description,
		Category:        cat,
		DurationMinutes: dur,
		PassingScore:    pass,
		Questions:       req.Questions,
	}

	created, err := h.questionSetRepo.Create(r.Context(), qs)
	if err != nil {
		slog.Error("failed to create question set", slog.Any("error", err), slog.Any("org_id", orgUUID))
		httpx.Error(w, http.StatusInternalServerError, "failed to create question set: "+err.Error())
		return
	}

	httpx.JSON(w, http.StatusCreated, created)
}

func (h *AdminHandler) UpdateQuestionSet(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	setID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid question set id")
		return
	}

	if _, ok := h.loadQuestionSetForStaff(w, r, setID); !ok {
		return
	}

	var req UpdateQuestionSetRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	name := strings.TrimSpace(req.Name)
	if name == "" {
		httpx.Error(w, http.StatusBadRequest, "question set name is required")
		return
	}

	cat := strings.TrimSpace(req.Category)
	if cat == "" {
		cat = "General Logic"
	}
	dur := req.DurationMinutes
	if dur <= 0 {
		dur = 30
	}
	pass := req.PassingScore
	if pass <= 0 || pass > 100 {
		pass = 70
	}

	qs := &model.QuestionSet{
		ID:              setID,
		Name:            name,
		Description:     req.Description,
		Category:        cat,
		DurationMinutes: dur,
		PassingScore:    pass,
		Questions:       req.Questions,
	}

	updated, err := h.questionSetRepo.Update(r.Context(), qs)
	if err != nil {
		if errors.Is(err, repository.ErrQuestionSetNotFound) {
			httpx.Error(w, http.StatusNotFound, "question set not found")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to update question set")
		return
	}

	httpx.JSON(w, http.StatusOK, updated)
}

func (h *AdminHandler) DeleteQuestionSet(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	setID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid question set id")
		return
	}

	if _, ok := h.loadQuestionSetForStaff(w, r, setID); !ok {
		return
	}

	if err := h.questionSetRepo.Delete(r.Context(), setID); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to delete question set")
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message": "Question set deleted successfully",
	})
}

func (h *AdminHandler) DuplicateQuestionSet(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	setID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid question set id")
		return
	}

	if _, ok := h.loadQuestionSetForStaff(w, r, setID); !ok {
		return
	}

	dup, err := h.questionSetRepo.Duplicate(r.Context(), setID)
	if err != nil {
		if errors.Is(err, repository.ErrQuestionSetNotFound) {
			httpx.Error(w, http.StatusNotFound, "question set not found")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to duplicate question set")
		return
	}

	httpx.JSON(w, http.StatusCreated, dup)
}

type UpdateOrgRequest struct {
	Slug         string `json:"slug,omitempty"`
	Name         string `json:"name"`
	ContactEmail string `json:"contact_email"`
	LogoURL      string `json:"logo_url"`
}

func (h *AdminHandler) GetCurrentOrganization(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	targetOrgID, ok := h.callerOrgID(w, r, claims)
	if !ok {
		return
	}
	org, err := h.orgRepo.GetByID(r.Context(), targetOrgID)
	if err != nil && claims.Role != model.RoleSuperadmin {
		httpx.JSON(w, http.StatusNotFound, map[string]string{"error": "organization not found"})
		return
	}
	if err != nil {
		// Superadmins fall back to the primary organization
		primaryID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
		if fallbackOrg, fErr := h.orgRepo.GetByID(r.Context(), primaryID); fErr == nil && fallbackOrg != nil {
			httpx.JSON(w, http.StatusOK, fallbackOrg)
			return
		}
		if fallbackOrg, fErr := h.orgRepo.GetBySlug(r.Context(), "acme"); fErr == nil && fallbackOrg != nil {
			httpx.JSON(w, http.StatusOK, fallbackOrg)
			return
		}
		httpx.JSON(w, http.StatusNotFound, map[string]string{"error": "organization not found"})
		return
	}

	httpx.JSON(w, http.StatusOK, org)
}

func (h *AdminHandler) UpdateOrganization(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	targetOrgID, ok := h.callerOrgID(w, r, claims)
	if !ok {
		return
	}
	var req UpdateOrgRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		return
	}

	org, err := h.orgRepo.Update(r.Context(), targetOrgID, req.Slug, req.Name, req.ContactEmail, req.LogoURL)
	if err != nil {
		if strings.Contains(err.Error(), "already in use") {
			httpx.JSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	httpx.JSON(w, http.StatusOK, org)
}

func (h *AdminHandler) UpdateCompanyDetails(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil || claims.Role != model.RoleSuperadmin {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized: superadmin access required"})
		return
	}

	idStr := chi.URLParam(r, "id")
	targetOrgID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid company id")
		return
	}

	var req UpdateOrgRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		return
	}

	org, err := h.orgRepo.Update(r.Context(), targetOrgID, req.Slug, req.Name, req.ContactEmail, req.LogoURL)
	if err != nil {
		if strings.Contains(err.Error(), "already in use") {
			httpx.JSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		httpx.JSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}

	httpx.JSON(w, http.StatusOK, org)
}

func (h *AdminHandler) ImportQuestionSetCSV(w http.ResponseWriter, r *http.Request) {
	idStr := chi.URLParam(r, "id")
	setID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid question set id")
		return
	}

	qs, ok := h.loadQuestionSetForStaff(w, r, setID)
	if !ok {
		return
	}

	var reader io.Reader
	if strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			httpx.Error(w, http.StatusBadRequest, "failed to parse multipart form: "+err.Error())
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			file, _, err = r.FormFile("csv")
		}
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "file or csv form field required")
			return
		}
		defer file.Close()
		reader = file
	} else {
		reader = r.Body
	}

	importResult, err := repository.ParseQuestionsFromCSV(reader, qs.Category)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "failed to parse CSV: "+err.Error())
		return
	}

	mode := r.URL.Query().Get("mode")
	if mode == "" {
		mode = r.FormValue("mode")
	}
	if mode == "" {
		mode = "replace"
	}

	var finalQuestions []model.MCQQuestion
	if mode == "append" {
		existing := qs.Questions
		finalQuestions = append(existing, importResult.Questions...)
	} else {
		finalQuestions = importResult.Questions
	}

	saved, err := h.questionSetRepo.ReplaceQuestions(r.Context(), setID, qs.ProgramID, finalQuestions)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to save questions: "+err.Error())
		return
	}

	qs.Questions = saved
	qs.TotalQuestions = len(saved)

	httpx.JSON(w, http.StatusOK, map[string]interface{}{
		"question_set":   qs,
		"imported_count": len(importResult.Questions),
		"total_count":    len(saved),
		"errors":         importResult.Errors,
	})
}

func (h *AdminHandler) CreateQuestionSetFromCSV(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	var orgUUID *uuid.UUID
	if claims.Role == model.RoleSuperadmin {
		// A superadmin may import into any organization
		if formOrg := r.FormValue("org_id"); formOrg != "" {
			if parsed, err := uuid.Parse(formOrg); err == nil && parsed != uuid.Nil {
				if _, err := h.orgRepo.GetByID(r.Context(), parsed); err == nil {
					orgUUID = &parsed
				}
			}
		}
		if orgUUID == nil {
			if queryOrg := r.URL.Query().Get("org_id"); queryOrg != "" {
				if parsed, err := uuid.Parse(queryOrg); err == nil && parsed != uuid.Nil {
					if _, err := h.orgRepo.GetByID(r.Context(), parsed); err == nil {
						orgUUID = &parsed
					}
				}
			}
		}
	}
	if orgUUID == nil {
		// Everyone else imports only into their own organization
		resolved, ok := h.callerOrgID(w, r, claims)
		if !ok {
			return
		}
		orgUUID = &resolved
	}

	var reader io.Reader
	var filename string
	setName := r.FormValue("name")
	category := r.FormValue("category")
	durationStr := r.FormValue("duration_minutes")
	passingStr := r.FormValue("passing_score")

	if strings.Contains(r.Header.Get("Content-Type"), "multipart/form-data") {
		if err := r.ParseMultipartForm(10 << 20); err != nil {
			httpx.Error(w, http.StatusBadRequest, "failed to parse multipart form: "+err.Error())
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			file, header, err = r.FormFile("csv")
		}
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "file or csv form field required")
			return
		}
		defer file.Close()
		reader = file
		if header != nil {
			filename = header.Filename
		}
	} else {
		reader = r.Body
	}

	if category == "" {
		category = "General Assessment"
	}

	importResult, err := repository.ParseQuestionsFromCSV(reader, category)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "failed to parse CSV: "+err.Error())
		return
	}

	if setName == "" {
		if filename != "" {
			setName = strings.TrimSuffix(filename, ".csv")
			setName = strings.TrimSuffix(setName, ".CSV")
		} else {
			setName = "Imported Question Bank"
		}
	}

	duration := 30
	if durationStr != "" {
		if d, err := strconv.Atoi(durationStr); err == nil && d > 0 {
			duration = d
		}
	}
	passingScore := 70
	if passingStr != "" {
		if p, err := strconv.Atoi(passingStr); err == nil && p > 0 && p <= 100 {
			passingScore = p
		}
	}

	newQS := &model.QuestionSet{
		ID:              uuid.New(),
		OrganizationID:  orgUUID,
		Name:            setName,
		Category:        category,
		DurationMinutes: duration,
		PassingScore:    passingScore,
		Questions:       importResult.Questions,
	}

	created, err := h.questionSetRepo.Create(r.Context(), newQS)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to create question set: "+err.Error())
		return
	}

	httpx.JSON(w, http.StatusCreated, map[string]interface{}{
		"question_set":   created,
		"imported_count": len(importResult.Questions),
		"errors":         importResult.Errors,
	})
}

func (h *AdminHandler) DeleteCompany(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil || claims.Role != model.RoleSuperadmin {
		httpx.JSON(w, http.StatusForbidden, map[string]string{"error": "forbidden: superadmin only"})
		return
	}

	idStr := chi.URLParam(r, "id")
	orgID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid company id")
		return
	}

	if orgID == uuid.MustParse("00000000-0000-0000-0000-000000000001") {
		httpx.Error(w, http.StatusBadRequest, "cannot delete primary system organization")
		return
	}

	if err := h.orgRepo.Delete(r.Context(), orgID); err != nil {
		if errors.Is(err, repository.ErrOrgNotFound) {
			httpx.Error(w, http.StatusNotFound, "company not found")
			return
		}
		httpx.Error(w, http.StatusInternalServerError, "failed to delete company: "+err.Error())
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message": "company deleted successfully",
		"id":      orgID.String(),
	})
}

// ------------------------------------------------------------------------------------------------
// Team Management & Admin/Superadmin Invitations
// ------------------------------------------------------------------------------------------------

type CreateInvitationRequest struct {
	Email          string  `json:"email"`
	Role           string  `json:"role"` // "org_admin", "reviewer", "mentor", "superadmin"
	OrganizationID *string `json:"organization_id,omitempty"`
	ProgramID      *string `json:"program_id,omitempty"`
}

func (h *AdminHandler) GetTeam(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	ctx := r.Context()
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))

	// Superadmin viewing platform superadmins
	if claims.Role == model.RoleSuperadmin && scope == "superadmin" {
		members, err := h.userRepo.ListSuperadmins(ctx)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "failed to list superadmins: "+err.Error())
			return
		}
		invs, err := h.invitationRepo.ListSuperadminInvitations(ctx)
		if err != nil {
			httpx.Error(w, http.StatusInternalServerError, "failed to list superadmin invitations: "+err.Error())
			return
		}
		if members == nil {
			members = []*model.User{}
		}
		if invs == nil {
			invs = []*model.Invitation{}
		}
		httpx.JSON(w, http.StatusOK, map[string]any{
			"scope":       "superadmin",
			"members":     members,
			"invitations": invs,
		})
		return
	}

	// Organization team view
	orgID, err := h.resolveOrgID(r, claims)
	if err != nil {
		httpx.Error(w, http.StatusForbidden, "organization context required: "+err.Error())
		return
	}

	org, err := h.orgRepo.GetByID(ctx, orgID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "organization not found")
		return
	}

	members, err := h.userRepo.ListByOrganization(ctx, orgID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to list team members: "+err.Error())
		return
	}
	invs, err := h.invitationRepo.ListByOrganization(ctx, orgID)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to list invitations: "+err.Error())
		return
	}
	if members == nil {
		members = []*model.User{}
	}
	if invs == nil {
		invs = []*model.Invitation{}
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"scope":        "organization",
		"organization": org,
		"members":      members,
		"invitations":  invs,
	})
}

func (h *AdminHandler) CreateInvitation(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	var req CreateInvitationRequest
	if err := httpx.Decode(w, r, &req); err != nil {
		return
	}

	req.Email = strings.TrimSpace(strings.ToLower(req.Email))
	if req.Email == "" || !strings.Contains(req.Email, "@") {
		httpx.Error(w, http.StatusBadRequest, "a valid email address is required")
		return
	}

	if req.Role == "" {
		req.Role = model.RoleOrgAdmin
	}
	if req.Role != model.RoleOrgAdmin && req.Role != model.RoleSuperadmin && req.Role != model.RoleMentor {
		httpx.Error(w, http.StatusBadRequest, "invalid role: must be org_admin, mentor, or superadmin")
		return
	}

	ctx := r.Context()
	var targetOrgPtr *uuid.UUID

	if req.Role == model.RoleSuperadmin {
		// Only superadmins can invite other superadmins
		if claims.Role != model.RoleSuperadmin {
			httpx.Error(w, http.StatusForbidden, "only superadmins can invite platform superadmins")
			return
		}
		targetOrgPtr = nil

		// Check if user is already superadmin
		if existing, _ := h.userRepo.GetByEmail(ctx, req.Email); existing != nil && existing.Role == model.RoleSuperadmin {
			httpx.Error(w, http.StatusConflict, "user is already a platform superadmin")
			return
		}
	} else {
		// Reviewers cannot invite anyone
		if claims.Role == model.RoleReviewer {
			httpx.Error(w, http.StatusForbidden, "reviewers do not have permission to invite administrators")
			return
		}

		if claims.Role == model.RoleSuperadmin {
			// Superadmin inviting an org_admin, reviewer, or mentor
			if req.OrganizationID != nil && strings.TrimSpace(*req.OrganizationID) != "" {
				parsed, err := uuid.Parse(strings.TrimSpace(*req.OrganizationID))
				if err != nil {
					httpx.Error(w, http.StatusBadRequest, "invalid organization_id")
					return
				}
				targetOrgPtr = &parsed
			} else {
				resolved, err := h.resolveOrgID(r, claims)
				if err != nil {
					httpx.Error(w, http.StatusBadRequest, "organization context required to invite company admin")
					return
				}
				targetOrgPtr = &resolved
			}
		} else {
			// org_admin inviting to their own organization
			if claims.OrganizationID == nil || *claims.OrganizationID == uuid.Nil {
				httpx.Error(w, http.StatusBadRequest, "caller has no associated organization")
				return
			}
			targetOrgPtr = claims.OrganizationID
		}

		// Verify target organization exists
		if targetOrgPtr != nil {
			if _, err := h.orgRepo.GetByID(ctx, *targetOrgPtr); err != nil {
				httpx.Error(w, http.StatusNotFound, "target organization not found")
				return
			}
		}

		// Check if user already exists with this role in this organization
		if existing, _ := h.userRepo.GetByEmail(ctx, req.Email); existing != nil {
			if existing.OrganizationID != nil && targetOrgPtr != nil && *existing.OrganizationID == *targetOrgPtr && existing.Role == req.Role {
				httpx.Error(w, http.StatusConflict, "user is already a member of this organization with this role")
				return
			}
		}
	}

	var targetProgPtr *uuid.UUID
	if req.ProgramID != nil && strings.TrimSpace(*req.ProgramID) != "" {
		parsedProg, err := uuid.Parse(strings.TrimSpace(*req.ProgramID))
		if err != nil {
			httpx.Error(w, http.StatusBadRequest, "invalid program_id")
			return
		}
		if targetOrgPtr != nil {
			prog, err := h.programRepo.GetByID(ctx, parsedProg)
			if err != nil || prog.OrganizationID != *targetOrgPtr {
				httpx.Error(w, http.StatusBadRequest, "program does not exist in target organization")
				return
			}
		}
		targetProgPtr = &parsedProg
	}

	// Generate 32-byte secure token
	tokenBytes := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, tokenBytes); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to generate secure invitation token")
		return
	}
	token := hex.EncodeToString(tokenBytes)
	expiresAt := time.Now().Add(7 * 24 * time.Hour)

	inv := &model.Invitation{
		Email:          req.Email,
		Role:           req.Role,
		OrganizationID: targetOrgPtr,
		ProgramID:      targetProgPtr,
		Token:          token,
		InvitedBy:      &claims.UserID,
		Status:         model.InvitationStatusPending,
		ExpiresAt:      expiresAt,
	}

	created, err := h.invitationRepo.Create(ctx, inv)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to record invitation: "+err.Error())
		return
	}

	// Prepare email details
	inviteURL := fmt.Sprintf("%s/invite/accept?token=%s", h.frontendURL, token)
	inviterName := ""
	if u, err := h.userRepo.GetByID(ctx, claims.UserID); err == nil && u != nil {
		inviterName = u.Name
	}
	if inviterName == "" {
		inviterName = claims.Email
	}

	orgName := ""
	if targetOrgPtr != nil {
		if org, err := h.orgRepo.GetByID(ctx, *targetOrgPtr); err == nil && org != nil {
			orgName = org.Name
			created.OrganizationName = org.Name
			created.OrganizationSlug = org.Slug
			created.OrganizationLogo = org.LogoURL
		}
	}
	created.InvitedByName = inviterName

	// Dispatch email asynchronously
	if h.emailSvc != nil {
		_ = h.emailSvc.SendAdminInvitationEmail(req.Email, inviterName, req.Role, orgName, inviteURL)
	}

	httpx.JSON(w, http.StatusCreated, map[string]any{
		"message":    "Invitation sent successfully",
		"invitation": created,
		"invite_url": inviteURL,
	})
}

func (h *AdminHandler) RevokeInvitation(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	idStr := chi.URLParam(r, "id")
	invID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid invitation id")
		return
	}

	ctx := r.Context()
	inv, err := h.invitationRepo.GetByID(ctx, invID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "invitation not found")
		return
	}

	// Permission checks
	if inv.Role == model.RoleSuperadmin {
		if claims.Role != model.RoleSuperadmin {
			httpx.Error(w, http.StatusForbidden, "only superadmins can revoke superadmin invitations")
			return
		}
	} else if claims.Role != model.RoleSuperadmin {
		if claims.OrganizationID == nil || inv.OrganizationID == nil || *claims.OrganizationID != *inv.OrganizationID {
			httpx.Error(w, http.StatusForbidden, "cannot revoke invitation for another organization")
			return
		}
	}

	if err := h.invitationRepo.UpdateStatus(ctx, inv.ID, model.InvitationStatusRevoked); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to revoke invitation: "+err.Error())
		return
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message": "Invitation revoked successfully",
		"id":      inv.ID.String(),
	})
}

func (h *AdminHandler) ResendInvitation(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	idStr := chi.URLParam(r, "id")
	invID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid invitation id")
		return
	}

	ctx := r.Context()
	inv, err := h.invitationRepo.GetByID(ctx, invID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "invitation not found")
		return
	}

	// Permission checks
	if inv.Role == model.RoleSuperadmin {
		if claims.Role != model.RoleSuperadmin {
			httpx.Error(w, http.StatusForbidden, "only superadmins can resend superadmin invitations")
			return
		}
	} else if claims.Role != model.RoleSuperadmin {
		if claims.OrganizationID == nil || inv.OrganizationID == nil || *claims.OrganizationID != *inv.OrganizationID {
			httpx.Error(w, http.StatusForbidden, "cannot resend invitation for another organization")
			return
		}
	}

	if inv.Status != model.InvitationStatusPending {
		httpx.Error(w, http.StatusBadRequest, "only pending invitations can be resent")
		return
	}

	// Refresh expiration by 7 days
	newExpiresAt := time.Now().Add(7 * 24 * time.Hour)
	if err := h.invitationRepo.RefreshExpiration(ctx, inv.ID, newExpiresAt); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to update invitation expiration: "+err.Error())
		return
	}
	inv.ExpiresAt = newExpiresAt

	// Resend email
	inviteURL := fmt.Sprintf("%s/invite/accept?token=%s", h.frontendURL, inv.Token)
	inviterName := ""
	if u, err := h.userRepo.GetByID(ctx, claims.UserID); err == nil && u != nil {
		inviterName = u.Name
	}
	if inviterName == "" {
		inviterName = claims.Email
	}

	orgName := ""
	if inv.OrganizationID != nil {
		if org, err := h.orgRepo.GetByID(ctx, *inv.OrganizationID); err == nil && org != nil {
			orgName = org.Name
		}
	}

	if h.emailSvc != nil {
		_ = h.emailSvc.SendAdminInvitationEmail(inv.Email, inviterName, inv.Role, orgName, inviteURL)
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message":    "Invitation resent successfully",
		"invitation": inv,
		"invite_url": inviteURL,
	})
}

func (h *AdminHandler) RemoveMember(w http.ResponseWriter, r *http.Request) {
	claims, ok := middleware.GetUser(r.Context())
	if !ok || claims == nil {
		httpx.JSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}

	idStr := chi.URLParam(r, "id")
	targetUserID, err := uuid.Parse(idStr)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid member id")
		return
	}

	if targetUserID == claims.UserID {
		httpx.Error(w, http.StatusBadRequest, "you cannot remove yourself from the organization")
		return
	}

	ctx := r.Context()
	targetUser, err := h.userRepo.GetByID(ctx, targetUserID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "member not found")
		return
	}

	if targetUser.Role == model.RoleSuperadmin {
		if claims.Role != model.RoleSuperadmin {
			httpx.Error(w, http.StatusForbidden, "only superadmins can manage superadmin accounts")
			return
		}
		// Count superadmins to prevent removing the only remaining superadmin
		superadmins, _ := h.userRepo.ListSuperadmins(ctx)
		if len(superadmins) <= 1 {
			httpx.Error(w, http.StatusBadRequest, "cannot remove the only platform superadmin")
			return
		}
		// Demote superadmin to candidate
		if err := h.userRepo.UpdateOrgAndRole(ctx, targetUserID, nil, model.RoleCandidate, targetUser.Name); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "failed to update user role: "+err.Error())
			return
		}
	} else {
		// Org admin or reviewer removal
		if claims.Role != model.RoleSuperadmin {
			if claims.OrganizationID == nil || targetUser.OrganizationID == nil || *claims.OrganizationID != *targetUser.OrganizationID {
				httpx.Error(w, http.StatusForbidden, "cannot remove member of another organization")
				return
			}
		}
		if err := h.userRepo.RemoveFromOrganization(ctx, targetUserID); err != nil {
			httpx.Error(w, http.StatusInternalServerError, "failed to remove member: "+err.Error())
			return
		}
	}

	httpx.JSON(w, http.StatusOK, map[string]any{
		"message": "Member removed successfully",
		"id":      targetUserID.String(),
	})
}
