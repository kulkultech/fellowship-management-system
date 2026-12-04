package handler_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/kulkul/backend/internal/ai"
	"github.com/kulkul/backend/internal/config"
	"github.com/kulkul/backend/internal/handler"
	"github.com/kulkul/backend/internal/repository"
	"github.com/kulkul/backend/pkg/storage"
)

// newVoiceHandler returns a handler with in-memory repositories, an unconfigured Cloudflare evaluator
// and one interview session whose invite token is "voice-token".
func newVoiceHandler(t *testing.T) *handler.AIInterviewHandler {
	t.Helper()
	aiRepo := repository.NewAIInterviewRepository(nil)
	if _, err := aiRepo.CreateInvitationWithTrack(context.Background(), uuid.New(), uuid.New(), nil, "voice-token", time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("create interview: %v", err)
	}
	store, _ := storage.NewLocalStorage(t.TempDir())
	evaluator := ai.NewCloudflareEvaluator(config.CloudflareConfig{}, slog.Default())
	return handler.NewAIInterviewHandler(aiRepo, repository.NewApplicantRepository(nil), repository.NewProgramRepository(nil),
		repository.NewTrackRepository(nil), evaluator, store)
}

func voiceRequest(token, path, contentType string, body []byte) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/interviews/"+token+path, bytes.NewReader(body))
	r.Header.Set("Content-Type", contentType)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("inviteToken", token)
	return r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
}

func TestVoiceEndpoints_RequireKnownInviteToken(t *testing.T) {
	// Run in a temp dir so a speech cache write, if one ever happened, stays out of the repo
	t.Chdir(t.TempDir())
	h := newVoiceHandler(t)

	for _, token := range []string{"no-such-token", "demo-never-loaded", ""} {
		w := httptest.NewRecorder()
		h.SynthesizeSpeech(w, voiceRequest(token, "/tts", "application/json", []byte(`{"text":"hello"}`)))
		if w.Code != http.StatusNotFound {
			t.Errorf("tts with token %q: want 404, got %d", token, w.Code)
		}

		w = httptest.NewRecorder()
		h.TranscribeSpeech(w, voiceRequest(token, "/transcribe", "audio/wav", []byte("RIFF....WAVE")))
		if w.Code != http.StatusNotFound {
			t.Errorf("transcribe with token %q: want 404, got %d", token, w.Code)
		}
	}
}

func TestSynthesizeSpeech_RejectsUnknownSpeakerAndLargeBody(t *testing.T) {
	t.Chdir(t.TempDir())
	h := newVoiceHandler(t)

	w := httptest.NewRecorder()
	h.SynthesizeSpeech(w, voiceRequest("voice-token", "/tts", "application/json", []byte(`{"text":"hello","speaker":"x1"}`)))
	if w.Code != http.StatusBadRequest {
		t.Errorf("unknown speaker: want 400, got %d", w.Code)
	}

	big := []byte(`{"text":"` + strings.Repeat("a", 20<<10) + `"}`)
	w = httptest.NewRecorder()
	h.SynthesizeSpeech(w, voiceRequest("voice-token", "/tts", "application/json", big))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("20 KB body: want 413, got %d", w.Code)
	}
}

func TestVoiceEndpoints_HideProviderErrors(t *testing.T) {
	t.Chdir(t.TempDir())
	h := newVoiceHandler(t)

	// The evaluator has no Cloudflare credentials, so both calls fail inside the provider layer
	w := httptest.NewRecorder()
	h.SynthesizeSpeech(w, voiceRequest("voice-token", "/tts", "application/json", []byte(`{"text":"hello","speaker":"orion"}`)))
	if w.Code != http.StatusBadGateway {
		t.Fatalf("tts: want 502, got %d: %s", w.Code, w.Body.String())
	}
	if body := w.Body.String(); strings.Contains(body, "Cloudflare") || strings.Contains(body, "credentials") {
		t.Errorf("tts error leaks provider detail: %s", body)
	}

	w = httptest.NewRecorder()
	h.TranscribeSpeech(w, voiceRequest("voice-token", "/transcribe", "audio/wav", []byte("RIFF....WAVE")))
	if w.Code != http.StatusBadGateway {
		t.Fatalf("transcribe: want 502, got %d: %s", w.Code, w.Body.String())
	}
	if body := w.Body.String(); strings.Contains(body, "Cloudflare") || strings.Contains(body, "credentials") {
		t.Errorf("transcribe error leaks provider detail: %s", body)
	}
}

func TestTranscribeSpeech_RejectsOversizedAudio(t *testing.T) {
	t.Chdir(t.TempDir())
	h := newVoiceHandler(t)

	w := httptest.NewRecorder()
	h.TranscribeSpeech(w, voiceRequest("voice-token", "/transcribe", "audio/wav", make([]byte, 27<<20)))
	if w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("27 MB raw body: want 413, got %d", w.Code)
	}
}

func getSession(h *handler.AIInterviewHandler, token string) int {
	r := httptest.NewRequest(http.MethodGet, "/interviews/"+token, nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("inviteToken", token)
	r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.GetSession(w, r)
	return w.Code
}

func TestDemoRooms_OffByDefault(t *testing.T) {
	t.Chdir(t.TempDir())
	h := newVoiceHandler(t)

	for _, token := range []string{"demo", "demo-interview-token", "demo-made-up"} {
		if code := getSession(h, token); code != http.StatusNotFound {
			t.Errorf("demo off, GET %q: want 404, got %d", token, code)
		}
	}
	// A real invite still works
	if code := getSession(h, "voice-token"); code != http.StatusOK {
		t.Errorf("real token: want 200, got %d", code)
	}
}

func TestDemoRooms_OnlyFixedTokensWhenEnabled(t *testing.T) {
	t.Chdir(t.TempDir())
	h := newVoiceHandler(t)
	h.SetDemoEnabled(true)

	if code := getSession(h, "demo"); code != http.StatusOK {
		t.Errorf("GET demo: want 200, got %d", code)
	}
	if code := getSession(h, "demo-made-up"); code != http.StatusNotFound {
		t.Errorf("GET demo-made-up: want 404, got %d", code)
	}

	// Speech works in the loaded demo room, but not for a made-up demo token
	w := httptest.NewRecorder()
	h.SynthesizeSpeech(w, voiceRequest("demo", "/tts", "application/json", []byte(`{"text":"hi","speaker":"x1"}`)))
	if w.Code != http.StatusBadRequest { // past the token check, stopped by the speaker check
		t.Errorf("tts in demo room: want 400 for the bad speaker, got %d", w.Code)
	}
	w = httptest.NewRecorder()
	h.SynthesizeSpeech(w, voiceRequest("demo-made-up", "/tts", "application/json", []byte(`{"text":"hi"}`)))
	if w.Code != http.StatusNotFound {
		t.Errorf("tts with made-up demo token: want 404, got %d", w.Code)
	}
}

// A demo interview saved while demo mode was on must not keep working as a normal interview once it is off.
func TestDemoRooms_SavedDemoRowBlockedWhenOff(t *testing.T) {
	t.Chdir(t.TempDir())
	aiRepo := repository.NewAIInterviewRepository(nil)
	if _, err := aiRepo.CreateInvitationWithTrack(context.Background(), uuid.New(), uuid.New(), nil, "demo-old-room", time.Now().Add(time.Hour)); err != nil {
		t.Fatalf("create interview: %v", err)
	}
	store, _ := storage.NewLocalStorage(t.TempDir())
	h := handler.NewAIInterviewHandler(aiRepo, repository.NewApplicantRepository(nil), repository.NewProgramRepository(nil),
		repository.NewTrackRepository(nil), ai.NewCloudflareEvaluator(config.CloudflareConfig{}, slog.Default()), store)

	if code := getSession(h, "demo-old-room"); code != http.StatusNotFound {
		t.Errorf("saved demo row with demo off: want 404, got %d", code)
	}
	r := httptest.NewRequest(http.MethodPost, "/interviews/demo-old-room/message", strings.NewReader(`{"message":"hello"}`))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("inviteToken", "demo-old-room")
	r = r.WithContext(context.WithValue(r.Context(), chi.RouteCtxKey, rctx))
	w := httptest.NewRecorder()
	h.SendMessage(w, r)
	if w.Code != http.StatusNotFound {
		t.Errorf("message to saved demo row with demo off: want 404, got %d", w.Code)
	}
}
