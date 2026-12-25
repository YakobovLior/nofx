package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var tokenPattern = regexp.MustCompile(`^[0-9]+:[A-Za-z0-9_-]+$`)
var chatPattern = regexp.MustCompile(`^(-?[0-9]+|@[A-Za-z0-9_]+)$`)

func Valid(token, chat string) bool {
	return tokenPattern.MatchString(token) && chatPattern.MatchString(chat)
}

var client = &http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

// Send never returns the request URL, which contains the bot token.
func Send(ctx context.Context, token, chat, message string) error {
	if !Valid(token, chat) {
		return fmt.Errorf("invalid Telegram credentials")
	}
	body, _ := json.Marshal(map[string]string{"chat_id": chat, "text": "[NOFX] " + strings.TrimSpace(message)})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.telegram.org/bot"+token+"/sendMessage", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("cannot create Telegram request")
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("Telegram connection failed")
	}
	defer res.Body.Close()
	var response struct {
		OK bool `json:"ok"`
	}
	if json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&response) != nil || !response.OK || res.StatusCode != 200 {
		return fmt.Errorf("Telegram rejected the message (HTTP %d)", res.StatusCode)
	}
	return nil
}
