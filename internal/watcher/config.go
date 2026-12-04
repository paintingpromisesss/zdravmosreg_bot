package watcher

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

type config struct {
	Doctor, Department, LPU, Kind, Polis, Birthday, Token, Chat, State string
	Interval time.Duration
	Days int
	Auth *sessionManager
}

func env(key, fallback string) string {
	if s := strings.TrimSpace(os.Getenv(key)); s != "" { return s }
	return fallback
}

func loadConfig(check bool) (config, error) {
	c := config{
		Doctor: env("DOCTOR_NAME", ""), Department: env("DEPARTMENT_ID", "76"),
		LPU: env("LPU_CODE", ""), Kind: env("APPOINTMENT_TYPE", "Прием пациентов с 18 лет"),
		Polis: strings.Join(strings.Fields(env("POLIS_NUMBER", "")), ""), Birthday: env("BIRTHDAY", ""),
		Token: env("TELEGRAM_BOT_TOKEN", ""), Chat: env("TELEGRAM_CHAT_ID", ""),
		State: env("STATE_FILE", "./data/state.json"),
	}
	var err error
	c.Interval, err = time.ParseDuration(env("POLL_INTERVAL", "10m"))
	if err != nil || c.Interval < time.Minute { return c, errors.New("POLL_INTERVAL must be at least 1m") }
	c.Days, err = strconv.Atoi(env("SCHEDULE_DAYS", "21"))
	if err != nil || c.Days < 1 || c.Days > 21 { return c, errors.New("SCHEDULE_DAYS must be 1..21") }
	if c.Doctor == "" { return c, errors.New("DOCTOR_NAME is required") }
	if (c.Polis == "") != (c.Birthday == "") { return c, errors.New("set both POLIS_NUMBER and BIRTHDAY, or neither") }
	for _, r := range c.Polis {
		if r < '0' || r > '9' { return c, errors.New("POLIS_NUMBER must contain digits (spaces are ignored)") }
	}
	if c.Birthday != "" {
		if _, err := time.Parse("2006-01-02", c.Birthday); err != nil { return c, errors.New("BIRTHDAY must be YYYY-MM-DD") }
	}
	if !check && (c.Token == "" || c.Chat == "") { return c, errors.New("TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID are required") }
	c.Auth = newSessionManager(c.State, env("PORTAL_AUTHORIZATION", ""), env("PORTAL_REFRESH_TOKEN", ""))
	return c, nil
}

func normalize(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.Join(strings.Fields(s), " ")), "ё", "е")
}
func (c config) scope() string {
	return strings.Join([]string{normalize(c.Doctor), c.Department, c.LPU, normalize(c.Kind), strconv.Itoa(c.Days)}, "|")
}
