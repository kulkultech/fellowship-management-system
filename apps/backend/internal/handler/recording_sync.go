package handler

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/kulkul/backend/internal/calendar"
	"github.com/kulkul/backend/internal/model"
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
	// ShareRecording gives each email view access
	ShareRecording(ctx context.Context, host, fileID string, emails []string) error
	// UnshareRecordingLink removes "anyone with the link" access
	UnshareRecordingLink(ctx context.Context, host, fileID string) error
}

// RecordingSync adds Google Meet recordings to sessions once Meet has finished processing them, and
// shares each one with the people invited to its session, and only them.
type RecordingSync struct {
	sessions *repository.SessionRepository
	finder   RecordingFinder
	logger   *slog.Logger
	// The first run also closes recordings FellowHire opened to anyone with the link before; later runs
	// only handle new ones, so a file Google won't change is tried once per start, not every few minutes.
	closedEarlier bool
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
	if !s.closedEarlier && s.finder.SharingEnabled() {
		s.closedEarlier = true
		s.closeRecordingLinks(ctx)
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
		if err := s.shareWithInvitees(ctx, sess, rec.FileID); err != nil {
			s.logger.Warn("recordings: share with invitees", slog.String("session_id", id.String()), slog.Any("error", err))
		}
	}
}

// shareWithInvitees gives the session's invitees view access to the recording file.
func (s *RecordingSync) shareWithInvitees(ctx context.Context, sess *model.ProgramSession, fileID string) error {
	attendees, err := s.sessions.GetSessionInvitedAttendees(ctx, sess.ProgramID, sess.TrackID, sess.TargetApplicantIDs, sess.MentorID)
	if err != nil {
		return err
	}
	var emails []string
	for _, a := range attendees {
		if e := strings.TrimSpace(a.Email); e != "" {
			emails = append(emails, e)
		}
	}
	return s.finder.ShareRecording(ctx, sess.GoogleCalendarHost, fileID, emails)
}

// closeRecordingLinks removes "anyone with the link" access from the recordings FellowHire opened that
// way before, and shares each session's recording with its invitees instead, since recordings opened by
// link weren't shared with anyone in particular.
func (s *RecordingSync) closeRecordingLinks(ctx context.Context) {
	recs, err := s.sessions.ListRecordingsOpenByLink(ctx)
	if err != nil {
		s.logger.Warn("recordings: list recordings open by link", slog.Any("error", err))
		return
	}
	closed := 0
	for _, rec := range recs {
		if fileID := calendar.DriveFileID(rec.SharedURL); fileID != "" {
			if err := s.finder.UnshareRecordingLink(ctx, rec.Host, fileID); err != nil {
				s.logger.Warn("recordings: could not turn off anyone with the link",
					slog.String("session_id", rec.SessionID.String()), slog.Any("error", err))
				continue // still open: try again on the next start
			}
		}
		if err := s.sessions.SetRecordingSharedByLink(ctx, rec.SessionID, ""); err != nil {
			s.logger.Warn("recordings: note link closed", slog.String("session_id", rec.SessionID.String()), slog.Any("error", err))
			continue
		}
		closed++
		if fileID := calendar.DriveFileID(rec.RecordingURL); fileID != "" {
			sess, err := s.sessions.GetSessionByID(ctx, rec.SessionID)
			if err == nil {
				err = s.shareWithInvitees(ctx, sess, fileID)
			}
			if err != nil {
				s.logger.Warn("recordings: share with invitees", slog.String("session_id", rec.SessionID.String()), slog.Any("error", err))
			}
		}
	}
	if len(recs) > 0 {
		s.logger.Info("recordings: turned off anyone with the link; shared with invitees instead",
			slog.Int("closed", closed), slog.Int("found", len(recs)))
	}
}
