package watcher

import (
	"strings"
	"testing"
	"path/filepath"
)

func TestMatchingBlocks(t *testing.T) {
	raw := `{"items":[{"lpu_code":"12","doctors":[{"id":"d1","displayName":"Тестовый Врач","schedule":[
	{"date":"2030-01-02","time_from":"08:00","time_to":"10:00","docBusyType":{"name":"Приём пациентов с 18 лет"},"count_tickets":2},
	{"date":"2030-01-02","time_from":"11:00","time_to":"12:00","docBusyType":{"name":"Прием пациентов с 18 лет"},"count_tickets":3},
	{"date":"2030-01-02","time_from":"13:00","time_to":"15:00","docBusyType":{"name":"Дистанционный прием"},"count_tickets":10}
	]}]}]}`
	c := config{Doctor:"тестовый врач",DoctorID:"d1",Kind:"Прием пациентов с 18 лет",LPU:"12"}
	s, err := parseSchedule(strings.NewReader(raw),c,"2030-01-01")
	if err != nil { t.Fatal(err) }
	if len(s.Counts)!=2 || s.Counts["2030-01-02 | 08:00 | 10:00"]!=2 || s.Counts["2030-01-02 | 11:00 | 12:00"]!=3 {
		t.Fatalf("unexpected counts: %v",s.Counts)
	}
	old := snapshot{DoctorID:s.DoctorID,Scope:s.Scope,Counts:map[string]int{
		"2030-01-02 | 08:00 | 10:00":4, "2030-01-02 | 11:00 | 12:00":1,
	}}
	delta := increases(old,s)
	if len(delta)!=1 || delta[0].After!=3 { t.Fatalf("unexpected changes %v",delta) }
	p := filepath.Join(t.TempDir(),"state.json")
	if err:=saveState(p,s); err!=nil { t.Fatal(err) }
	loaded,err:=readState(p)
	if err!=nil || len(increases(loaded,s))!=0 { t.Fatalf("state failed: %v",err) }
}

func TestInvalidResponse(t *testing.T) {
	for _, raw := range []string{`{}`, `{"items":[]}`, `<html>`} {
		if _, err:=parseSchedule(strings.NewReader(raw),config{},"2030-01-01"); err==nil {
			t.Fatalf("accepted invalid response %s",raw)
		}
	}
}

func TestReappearance(t *testing.T) {
	a:=snapshot{DoctorID:"1",Scope:"s",Counts:map[string]int{"x":1}}
	b:=snapshot{DoctorID:"1",Scope:"s",Counts:map[string]int{"x":0}}
	if len(increases(a,b))!=0 || len(increases(b,a))!=1 { t.Fatal("incorrect reappearance logic") }
}

func TestDiscoverAppointmentTypesWithoutSelectedType(t *testing.T){
 raw:=`{"items":[{"lpu_code":"12","doctors":[{"id":"d","displayName":"Test","schedule":[{"date":"2030-01-02","docBusyType":{"name":"Прием по очереди"},"count_tickets":0},{"date":"2030-01-03","docBusyType":{"name":"Приём по очереди"},"count_tickets":0},{"date":"2030-01-04","docBusyType":{"name":"Другой прием"},"count_tickets":1}]}]}]}`
 c:=config{Doctor:"Test",DoctorID:"d",LPU:"12",Department:"76",Kind:"missing"}
 s,e:=parseSchedule(strings.NewReader(raw),c,"2030-01-01")
 if e!=nil||len(s.Counts)!=0||len(s.Types)!=2||!hasType(s.Types,"Приём по очереди"){t.Fatalf("types=%v counts=%v err=%v",s.Types,s.Counts,e)}
 s.Scope+="|exact-v2"
 c.Kind="Другой прием"
 if len(typesForDoctor(c,s))!=2{t.Fatal("lost type list on switch")}
 c.Department="17"
 if len(typesForDoctor(c,s))!=0{t.Fatal("foreign type list accepted")}
}
