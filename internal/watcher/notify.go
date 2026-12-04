package watcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

func message(c config, changes []change) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Новые свободные талоны: %s\n%s\n", c.Doctor, c.Kind)
	for _, x := range changes {
		line := fmt.Sprintf("%s\n", x.Key)
		if len([]rune(b.String()+line)) > 3500 {
			b.WriteString("… и другие изменения\n")
			break
		}
		b.WriteString(line)
	}
	fmt.Fprintf(&b, "%s?departmentId=%s", portalURL, url.QueryEscape(c.Department))
	return b.String()
}

func notify(ctx context.Context, client *http.Client, c config, msg string) error {
	payload, _ := json.Marshal(map[string]string{"chat_id":c.Chat,"text":msg})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.telegram.org/bot"+c.Token+"/sendMessage", bytes.NewReader(payload))
	if err != nil { return errors.New("invalid Telegram configuration") }
	req.Header.Set("Content-Type","application/json")
	resp, err := client.Do(req)
	if err != nil { return errors.New("Telegram network request failed") }
	defer resp.Body.Close()
	var result struct { OK bool `json:"ok"` }
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result) != nil || !result.OK {
		return fmt.Errorf("Telegram delivery failed (HTTP %d)", resp.StatusCode)
	}
	return nil
}
