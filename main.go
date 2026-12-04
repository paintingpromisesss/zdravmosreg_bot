package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const apiURL = "https://zdrav.mosreg.ru/api/v2/emias/iemk/doctors"
const portalURL = "https://zdrav.mosreg.ru/appointments/make-records/doctors"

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

// Only the fields needed for public-facing appointment availability are decoded.
// Never persist the raw portal response.
type doctor struct {
	ID string
	Name string
	LPU string
	Schedule *[]block
}

type block struct {
	Date, From, To string
	Kind string
	Count *int
}

type wireResponse struct {
	Items *[]struct {
		LPU string `json:"lpu_code"`
		Doctors []struct {
			ID string `json:"id"`
			Name string `json:"displayName"`
			LPU string `json:"lpu_code"`
			Schedule *[]struct {
				Date string `json:"date"`
				From string `json:"time_from"`
				To string `json:"time_to"`
				Type struct { Name string `json:"name"` } `json:"docBusyType"`
				Count *int `json:"count_tickets"`
			} `json:"schedule"`
		} `json:"doctors"`
	} `json:"items"`
}

type snapshot struct {
	DoctorID string `json:"doctor_id"`
	LPU string `json:"lpu,omitempty"`
	Scope string `json:"scope"`
	Counts map[string]int `json:"counts"`
}

func (c config) scope() string {
	return strings.Join([]string{normalize(c.Doctor), c.Department, c.LPU, normalize(c.Kind), strconv.Itoa(c.Days)}, "|")
}

func parseSchedule(r io.Reader, c config, today string) (snapshot, error) {
	var raw wireResponse
	if err := json.NewDecoder(r).Decode(&raw); err != nil || raw.Items == nil {
		return snapshot{}, errors.New("unexpected API response: expected items array")
	}
	var found []doctor
	for _, item := range *raw.Items {
		for _, d := range item.Doctors {
			lpu := d.LPU
			if lpu == "" { lpu = item.LPU }
			if normalize(d.Name) != normalize(c.Doctor) || (c.LPU != "" && lpu != c.LPU) { continue }
			var schedule *[]block
			if d.Schedule != nil {
				bs := make([]block, 0, len(*d.Schedule))
				for _, b := range *d.Schedule {
					bs = append(bs, block{Date:b.Date, From:b.From, To:b.To, Kind:b.Type.Name, Count:b.Count})
				}
				schedule = &bs
			}
			found = append(found, doctor{ID:d.ID, Name:d.Name, LPU:lpu, Schedule:schedule})
		}
	}
	if len(found) == 0 { return snapshot{}, errors.New("doctor not found; check department, name, LPU and access") }
	if len(found) != 1 { return snapshot{}, errors.New("ambiguous doctor match; specify LPU_CODE") }
	d := found[0]
	if d.ID == "" || d.Schedule == nil { return snapshot{}, errors.New("doctor ID or schedule missing") }
	s := snapshot{DoctorID:d.ID, LPU:d.LPU, Scope:c.scope(), Counts:make(map[string]int)}
	matched := 0
	types := map[string]bool{}
	for _, b := range *d.Schedule {
		types[b.Kind] = true
		if normalize(b.Kind) != normalize(c.Kind) { continue }
		matched++
		if len(b.Date) < 10 || b.Count == nil || *b.Count < 0 {
			return snapshot{}, errors.New("invalid matching schedule block")
		}
		date := b.Date[:10]
		if _, err := time.Parse("2006-01-02", date); err != nil { return snapshot{}, errors.New("invalid schedule date") }
		if date < today { continue }
		key := strings.Join([]string{date, b.From, b.To}, " | ")
		s.Counts[key] += *b.Count
	}
	if matched == 0 && len(*d.Schedule) > 0 {
		names := make([]string, 0, len(types))
		for name := range types { names = append(names, name) }
		sort.Strings(names)
		return snapshot{}, fmt.Errorf("appointment type not found; API types: %q", names)
	}
	return s, nil
}

func newClient() *http.Client {
	return &http.Client{Timeout: 25*time.Second, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
}

type retryError struct { wait time.Duration; msg string }
func (e *retryError) Error() string { return e.msg }

func fetch(ctx context.Context, client *http.Client, c config) (snapshot, error) {
	u, _ := url.Parse(apiURL)
	q := u.Query()
	q.Set("departmentId", c.Department)
	q.Set("days", strconv.Itoa(c.Days))
	if c.LPU != "" { q.Set("lpuCode", c.LPU) }
	// Optional credentials are the user's own policy details, as used by the portal client.
	// No guessed identifiers, fabricated session or bypass of access controls.
	if c.Polis != "" { q.Set("number", c.Polis); q.Set("birthday", c.Birthday) }
	u.RawQuery = q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil { return snapshot{}, errors.New("cannot construct portal request") }
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "ZdravMosregWatcher/0.1")
	resp, err := client.Do(req)
	// net/http errors can contain the full URL including policy details. Never log them.
	if err != nil { return snapshot{}, errors.New("portal network request failed") }
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusServiceUnavailable {
		wait := c.Interval
		if sec, e := strconv.Atoi(resp.Header.Get("Retry-After")); e == nil && sec > 0 && sec <= 86400 {
			wait = max(wait, time.Duration(sec)*time.Second)
		} else if t, e := http.ParseTime(resp.Header.Get("Retry-After")); e == nil {
			wait = max(wait, time.Until(t))
		}
		return snapshot{}, &retryError{wait:wait, msg:fmt.Sprintf("portal HTTP %d; backing off", resp.StatusCode)}
	}
	if resp.StatusCode != http.StatusOK {
		return snapshot{}, fmt.Errorf("portal HTTP %d (check access; no state reset)", resp.StatusCode)
	}
	today := time.Now().In(time.FixedZone("MSK", 3*3600)).Format("2006-01-02")
	summary, err := parseSchedule(io.LimitReader(resp.Body, 16<<20), c, today)
	if err != nil { return snapshot{}, err }
	return exactSchedule(ctx, client, c, summary)
}

type change struct { Key string; Before, After int }

func increases(old, current snapshot) []change {
	var changes []change
	if old.Scope != current.Scope || old.DoctorID != current.DoctorID { old.Counts = nil }
	for k, n := range current.Counts {
		if n > old.Counts[k] { changes = append(changes, change{k, old.Counts[k], n}) }
	}
	sort.Slice(changes, func(i,j int) bool { return changes[i].Key < changes[j].Key })
	return changes
}

func readState(path string) (snapshot, error) {
	var s snapshot
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) { return s, nil }
	if err != nil { return s, err }
	if err = json.Unmarshal(b, &s); err != nil || s.Counts == nil { return s, errors.New("invalid state file; refusing to overwrite") }
	return s, nil
}

func saveState(path string, s snapshot) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil { return err }
	f, err := os.CreateTemp(dir, ".state-*")
	if err != nil { return err }
	defer os.Remove(f.Name())
	defer f.Close()
	if err := json.NewEncoder(f).Encode(s); err != nil { return err }
	if err := f.Sync(); err != nil { return err }
	if err := f.Close(); err != nil { return err }
	return os.Rename(f.Name(), path)
}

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

func run(ctx context.Context, c config, check bool) error {
	client := newClient()
	if check {
		s, err := fetch(ctx, client, c)
		if err != nil { return err }
		total := 0
		for _, n := range s.Counts { total += n }
		fmt.Printf("API OK; exact slots: %d; available: %d\n",len(s.Counts),total)
		for _, x := range increases(snapshot{},s) { fmt.Printf("%s: %d\n",x.Key,x.After) }
		return nil
	}
	old, err := readState(c.State)
	if err != nil { return err }
	log.Printf("watcher started; interval=%s; authorized policy mode=%t",c.Interval,c.Polis!="")
	authAlerted := false
	for {
		wait := c.Interval
		current, err := fetch(ctx, client, c)
		if err == nil {
			if env("BOOK_MODE","notify") == "auto" {
				if handled, bookErr := autoBook(ctx, client, c, current); handled {
					if bookErr != nil { log.Printf("booking stopped: %v", bookErr) }
					<-ctx.Done(); return nil
				} else if bookErr != nil {
					log.Printf("booking skipped: %v",bookErr)
					var authErr *sessionError
					if errors.As(bookErr, &authErr) && authErr.rejected && !authAlerted {
						if e := notify(ctx, client, c, "Сессия ЗдравМосРег отклонена. Автозапись приостановлена; мониторинг талонов продолжается. Обновите токен локально и перезапустите сервис."); e == nil { authAlerted = true } else { log.Print("authorization notification delivery failed") }
					}
					var retry *retryError
					if errors.As(bookErr, &retry) { wait = max(wait, retry.wait) }
				}
			}
			changes := increases(old,current)
			if len(changes)>0 { err = notify(ctx,client,c,message(c,changes)) }
			if err == nil {
				err = saveState(c.State,current)
				if err == nil { old = current; log.Printf("check OK; increased blocks=%d",len(changes)) }
			}
		}
		if err != nil {
			log.Printf("check failed: %v",err)
			var retry *retryError
			if errors.As(err,&retry) { wait = max(wait,retry.wait) }
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done(): timer.Stop(); return nil
		case <-timer.C:
		}
	}
}

func main() {
	check := flag.Bool("check",false,"one read-only check, no notifications or state updates")
	book := flag.String("book","","explicitly book one exact slot: YYYY-MM-DDTHH:MM")
	appointments := flag.Bool("appointments",false,"read-only existing records check")
	authCheck := flag.Bool("auth-check",false,"refresh own session and check existing records; no booking")
	flag.Parse()
	c,err := loadConfig(*check || *book != "" || *appointments || *authCheck)
	if err != nil { log.Fatal(err) }
	ctx,stop := signal.NotifyContext(context.Background(),os.Interrupt,syscall.SIGTERM)
	defer stop()
	modes := 0
	for _, enabled := range []bool{*check, *book != "", *appointments, *authCheck} { if enabled { modes++ } }
	if modes > 1 { log.Fatal("choose one of -check, -appointments, -auth-check, -book") }
	if *authCheck {
		if c.Auth.seed == "" { log.Fatal("PORTAL_REFRESH_TOKEN required for -auth-check") }
		if err := listAppointments(ctx,c); err != nil { log.Fatal(err) }; return
	}
	if *appointments { if err := listAppointments(ctx,c); err != nil { log.Fatal(err) }; return }
	if *book != "" { if err := manualBook(ctx,c,*book); err != nil { log.Fatal(err) }; return }
	if !*check { if err := validateMode(c); err != nil { log.Fatal(err) } }
	if err := run(ctx,c,*check); err != nil { log.Fatal(err) }
}
