package telegram

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestSendPrefixAndNoTokenInErrors(t *testing.T) {
	old := client
	defer func() { client = old }()
	client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), `[NOFX] test`) {
			t.Error("missing label")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"ok":true}`)), Header: make(http.Header)}, nil
	})}
	if err := Send(context.Background(), "123:abc", "456", "test"); err != nil {
		t.Fatal(err)
	}
	client = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) { return nil, io.ErrUnexpectedEOF })}
	if err := Send(context.Background(), "123:abc", "456", "test"); err == nil || strings.Contains(err.Error(), "123:abc") {
		t.Fatal("unsafe error")
	}
}
