package handler

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/kulkul/backend/internal/calendar"
	"github.com/kulkul/backend/internal/repository"
)

const (
	recordingSyncEvery   = 15 * time.Minute
	recordingSyncFirstIn = 2 * time.Minute
	// Google keeps meeting records for 30 days; a recording is usually ready within an hour or two,
	// so sessions that ended in the last few days are enough to check.
	recordingLookback = 72 * time.Hour
	// Give the meeting a few minutes to wrap up past its scheduled end before looking
	recordingGrace = 5 * time.Minute
)

// RecordingFinder looks up a session's Meet recording and shares it; *calendar.Recordings does both.
type RecordingFinder interface {
	// host is the Google account that owns the session's Meet room ("" = the default account)
	FindRecording(ctx context.Context, host, meetingURL string, start, end time.Time) (*calendar.Recording, error)
	SharingEnabled() bool
	// ShareRecordingByLink lets anyone with the link view the recording
	ShareRecordingByLink(ctx context.Context, host, fileID string) error
	// ShareRecording gives each email view access; used when Google refuses link sharing
	ShareRecording(ctx context.Context, host, fileID string, emails []string) error
}

// RecordingSync adds Google Meet recordings to sessions once Meet has finished processing them, and
// opens each one to anyone with the link.
type RecordingSync struct {
	sessions *repository.SessionRepository
	finder   RecordingFinder
	logger   *slog.Logger
	// The first run also opens recordings saved earlier; later runs only handle new ones, so a
	// recording Google won't share (a link typed in by hand, a file the host doesn't own) is tried
	// once per start rather than every few minutes.
	sharedEarlier bool
}

func NewRecordingSync(sessions *repository.SessionRepository, finder RecordingFinder, logger *slog.Logger) *RecordingSync {
	if logger == nil {
		logger = slog.Default()
	}
	return &RecordingSync{sessions: sessions, finder: finder, logger: logger}
}

// Start checks for new recordings every few minutes until ctx is cancelled.
func (s *RecordingSync) Start(ctx context.Context) {
	go func() {
		timer := time.NewTimer(recordingSyncFirstIn)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				s.RunOnce(ctx, time.Now())
				timer.Reset(recordingSyncEvery)
			}
		}
	}()
}

// RunOnce saves the recording of every recently ended Meet session that has one ready.
func (s *RecordingSync) RunOnce(ctx context.Context, now time.Time) {
	if !s.sharedEarlier && s.finder.SharingEnabled() {
		s.sharedEarlier = true
		s.shareSavedRecordingsByLink(ctx)
	}

	ids, err := s.sessions.ListSessionsAwaitingRecording(ctx, now.Add(-recordingLookback), now.Add(-recordingGrace))
	if err != nil {
		s.logger.Warn("recordings: list sessions", slog.Any("error", err))
		return
	}
	for _, id := range ids {
		sess, err := s.sessions.GetSessionByID(ctx, id)
		if err != nil {
			continue
		}
		rec, err := s.finder.FindRecording(ctx, sess.GoogleCalendarHost, sess.MeetingURL, sess.StartTime, sess.EndTime)
		if err != nil {
			s.logger.Warn("recordings: could not look up the Meet recording", slog.String("session_id", id.String()), slog.Any("error", err))
			continue
		}
		if rec == nil {
			continue // not recorded, or Meet is still processing it
		}
		saved, err := s.sessions.SetRecordingURL(ctx, id, rec.URL)
		if err != nil {
			s.logger.Warn("recordings: save", slog.String("session_id", id.String()), slog.Any("error", err))
			continue
		}
		if !saved {
			continue
		}
		s.logger.Info("recordings: added the Meet recording to the session", slog.String("session_id", id.String()), slog.String("title", sess.Title))

		if !s.finder.SharingEnabled() {
			continue
		}
		if s.shareByLink(ctx, id, sess.GoogleCalendarHost, rec.FileID, rec.URL) {
			continue
		}
		// Google refused link sharing: give the invitees access, as before
		attendees, err := s.sessions.GetSessionInvitedAttendees(ctx, sess.ProgramID, sess.TrackID, sess.TargetApplicantIDs, sess.MentorID)
		if err != nil {
			s.logger.Warn("recordings: list invitees", slog.String("session_id", id.String()), slog.Any("error", err))
			continue
		}
		var emails []string
		for _, a := range attendees {
			if e := strings.TrimSpace(a.Email); e != "" {
				emails = append(emails, e)
			}
		}
		if err := s.finder.ShareRecording(ctx, sess.GoogleCalendarHost, rec.FileID, emails); err != nil {
			s.logger.Warn("recordings: share with invitees", slog.String("session_id", id.String()), slog.Any("error", err))
		}
	}
}

// shareByLink opens a recording to anyone with the link and notes it on the session. It reports
// whether that worked.
func (s *RecordingSync) shareByLink(ctx context.Context, sessionID uuid.UUID, host, fileID, recordingURL string) bool {
	if err := s.finder.ShareRecordingByLink(ctx, host, fileID); err != nil {
		s.logger.Warn("recordings: could not share with anyone who has the link",
			slog.String("session_id", sessionID.String()), slog.Any("error", err))
		return false
	}
	if err := s.sessions.MarkRecordingSharedByLink(ctx, sessionID, recordingURL); err != nil {
		s.logger.Warn("recordings: note link sharing", slog.String("session_id", sessionID.String()), slog.Any("error", err))
	}
	return true
}

// shareSavedRecordingsByLink opens the Drive recordings saved before link sharing, or edited since, to
// anyone with the link.
func (s *RecordingSync) shareSavedRecordingsByLink(ctx context.Context) {
	recs, err := s.sessions.ListRecordingsToShareByLink(ctx)
	if err != nil {
		s.logger.Warn("recordings: list recordings to share", slog.Any("error", err))
		return
	}
	shared := 0
	for _, rec := range recs {
		fileID := calendar.DriveFileID(rec.RecordingURL)
		if fileID == "" {
			continue
		}
		if s.shareByLink(ctx, rec.SessionID, rec.Host, fileID, rec.RecordingURL) {
			shared++
		}
	}
	if len(recs) > 0 {
		s.logger.Info("recordings: opened saved recordings to anyone with the link", slog.Int("shared", shared), slog.Int("found", len(recs)))
	}
}
