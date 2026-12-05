package watcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

const apiURL = "https://zdrav.mosreg.ru/api/v2/emias/iemk/doctors"
const portalURL = "https://zdrav.mosreg.ru/appointments/make-records/doctors"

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
  Facility struct{Name string `json:"name"`;Address string `json:"address"`} `json:"lpu"`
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
	Types []string `json:"appointment_types,omitempty"`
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
			if d.ID!=c.DoctorID||lpu!=c.LPU{continue}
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
	if len(found) != 1 { return snapshot{}, errors.New("ambiguous doctor identity; select another doctor") }
	d := found[0]
	if d.ID == "" || d.Schedule == nil { return snapshot{}, errors.New("doctor ID or schedule missing") }
	s := snapshot{DoctorID:d.ID, LPU:d.LPU, Scope:c.scope(), Counts:make(map[string]int)}
	types := map[string]string{}
	for _, b := range *d.Schedule {
		kind:=strings.TrimSpace(b.Kind)
		if kind!=""&&types[normalize(kind)]==""{types[normalize(kind)]=kind}
		if normalize(b.Kind) != normalize(c.Kind) { continue }
		if len(b.Date) < 10 || b.Count == nil || *b.Count < 0 {
			return snapshot{}, errors.New("invalid matching schedule block")
		}
		date := b.Date[:10]
		if _, err := time.Parse("2006-01-02", date); err != nil { return snapshot{}, errors.New("invalid schedule date") }
		if date < today { continue }
		key := strings.Join([]string{date, b.From, b.To}, " | ")
		s.Counts[key] += *b.Count
	}
	// Discover types even if the currently selected type is temporarily absent.
	for _,name:=range types{s.Types=append(s.Types,name)}
	sort.Strings(s.Types)
	return s, nil
}

type retryError struct { wait time.Duration; msg string }
func (e *retryError) Error() string { return e.msg }

func fetch(ctx context.Context, client *http.Client, c config) (snapshot, error) {
 if !c.ready(){return snapshot{},errors.New("select specialty, doctor and appointment type in Telegram")}
	u, _ := url.Parse(apiURL)
	q := u.Query()
	q.Set("departmentId", c.Department)
	q.Set("days", strconv.Itoa(scheduleDays))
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
