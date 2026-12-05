package watcher

import (
	"errors"
	"os"
	"strconv"
	"strings"
	"time"
)

const scheduleDays = 21
const defaultInterval = 10*time.Minute

type config struct {
	Doctor, Department, LPU, Kind, Polis, Birthday, Token, Chat, State string
	Interval time.Duration
 DoctorID, DepartmentName string
}

func env(key, fallback string) string {
	if s := strings.TrimSpace(os.Getenv(key)); s != "" { return s }
	return fallback
}

func loadConfig(check bool) (config, error) {
	c := config{
		Polis: strings.Join(strings.Fields(env("POLIS_NUMBER", "")), ""), Birthday: env("BIRTHDAY", ""),
		Token: env("TELEGRAM_BOT_TOKEN", ""), Chat: env("TELEGRAM_CHAT_ID", ""),
		State: env("STATE_FILE", "./data/state.json"),
	}
	c.Interval = defaultInterval
	if (c.Polis == "") != (c.Birthday == "") { return c, errors.New("set both POLIS_NUMBER and BIRTHDAY, or neither") }
	for _, r := range c.Polis {
		if r < '0' || r > '9' { return c, errors.New("POLIS_NUMBER must contain digits (spaces are ignored)") }
	}
	if c.Birthday != "" {
		if _, err := time.Parse("2006-01-02", c.Birthday); err != nil { return c, errors.New("BIRTHDAY must be YYYY-MM-DD") }
	}
	if !check && (c.Token == "" || c.Chat == "") { return c, errors.New("TELEGRAM_BOT_TOKEN and TELEGRAM_CHAT_ID are required") }
	return c, nil
}

func normalize(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.Join(strings.Fields(s), " ")), "ё", "е")
}
func (c config) scope() string {
	return strings.Join([]string{"id:"+c.DoctorID, c.Department, c.LPU, normalize(c.Kind), strconv.Itoa(scheduleDays)}, "|")
}

func (c config) doctorReady()bool{return c.Department!=""&&c.Doctor!=""&&c.DoctorID!=""&&c.LPU!=""}
func (c config) ready()bool{return c.doctorReady()&&c.Kind!=""}
