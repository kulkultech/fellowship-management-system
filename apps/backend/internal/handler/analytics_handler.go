package handler

import (
	"log/slog"
	"math"
	"net/http"

	"github.com/kulkul/backend/internal/httpx"
	"github.com/kulkul/backend/internal/repository"
)

// AnalyticsHandler serves each program's numbers, section by section, to its admins and mentors.
type AnalyticsHandler struct {
	analyticsRepo *repository.AnalyticsRepository
	programRepo   *repository.ProgramRepository
	mentorRepo    *repository.MentorRepository
	sessionRepo   *repository.SessionRepository
}

func NewAnalyticsHandler(
	analyticsRepo *repository.AnalyticsRepository,
	programRepo *repository.ProgramRepository,
	mentorRepo *repository.MentorRepository,
	sessionRepo *repository.SessionRepository,
) *AnalyticsHandler {
	return &AnalyticsHandler{analyticsRepo: analyticsRepo, programRepo: programRepo, mentorRepo: mentorRepo, sessionRepo: sessionRepo}
}

// GetProgramAnalytics handles GET /api/v1/programs/{programId}/analytics
func (h *AnalyticsHandler) GetProgramAnalytics(w http.ResponseWriter, r *http.Request) {
	program, ok := authorizeProgramStaff(w, r, h.programRepo, h.mentorRepo)
	if !ok {
		return
	}
	stats, err := h.analyticsRepo.ProgramAnalytics(r.Context(), program.ID)
	if err != nil {
		slog.Error("program analytics failed", slog.String("program_id", program.ID.String()), slog.Any("error", err))
		httpx.Error(w, http.StatusInternalServerError, "failed to load analytics")
		return
	}

	// Attendance uses the same per-fellow summary as the Sessions & Attendance view, so both agree
	if h.sessionRepo != nil {
		if summaries, err := h.sessionRepo.GetFellowAttendanceSummary(r.Context(), program.ID); err == nil && len(summaries) > 0 {
			sum := 0
			for _, s := range summaries {
				sum += s.AttendanceRate
				switch s.Status {
				case "Good":
					stats.Sessions.Good++
				case "Warning":
					stats.Sessions.Warning++
				default:
					stats.Sessions.AtRisk++
				}
			}
			avg := int(math.Round(float64(sum) / float64(len(summaries))))
			stats.Sessions.AvgAttendanceRate = &avg
		} else if err != nil {
			slog.Warn("program analytics: attendance summary failed", slog.Any("error", err))
		}
	}
	httpx.JSON(w, http.StatusOK, stats)
}
