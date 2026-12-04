package watcher

import (
	"net/http"
	"time"
)

func newClient() *http.Client {
	return &http.Client{Timeout: 25*time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}
