package web

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/iSentinel/ukraine-status-panel-hub/internal/notify"
)

// maxToken is the longest request with a token, in bytes.
const maxToken = 1024

// Phone sends messages to the phone. notify.Notifier is the real one.
type Phone interface {
	Test(ctx context.Context) error
	Chats(ctx context.Context, token string) ([]notify.Chat, error)
}

// addPhone adds the addresses that help to set up the messages.
func addPhone(mux *http.ServeMux, phone Phone) {
	own := http.NewCrossOriginProtection()
	mux.Handle("POST /api/phone/test", own.Handler(testPhone(phone)))
	mux.Handle("POST /api/phone/chats", own.Handler(findChats(phone)))
}

// testPhone answers POST /api/phone/test: it sends a message with the saved
// setup and says what went wrong.
func testPhone(phone Phone) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := phone.Test(r.Context()); err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// findChats answers POST /api/phone/chats: who has written to the bot. An
// empty token means the one that the Hub has.
func findChats(phone Phone) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var question struct{ Token string }
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxToken)).Decode(&question); err != nil {
			http.Error(w, "This is not a token.", http.StatusBadRequest)
			return
		}
		found, err := phone.Chats(r.Context(), question.Token)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnprocessableEntity)
			return
		}
		send(w, found)
	}
}
