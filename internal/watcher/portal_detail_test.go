package watcher

import (
 "strings"
 "encoding/json"
 "testing"
 "time"
)
func TestDetailFilters(t *testing.T){
 raw:=`{"id":"d","lpu_code":"l","schedule":[{"date":"2030-01-02T00:00:00+03:00","time":"10:12","end_time":"10:24","docBusyName":"Приём пациентов с 18 лет","busy":false,"access":true},{"date":"2030-01-02","time":"10:24","end_time":"10:36","docBusyName":"Прием пациентов с 18 лет","busy":true,"access":false},{"date":"2030-01-02","time":"11:00","end_time":"11:12","docBusyName":"Диспансерное наблюдение","busy":false,"access":true},{"date":"2030-01-02","time":"12:00","end_time":"12:12","docBusyName":"Прием пациентов с 18 лет","busy":false,"access":false}]}`
 s,e:=parseDetail(strings.NewReader(raw),config{Kind:"Прием пациентов с 18 лет"},"d","l","2030-01-02",time.Date(2030,1,1,0,0,0,0,msk))
 if e!=nil||len(s)!=1||s["2030-01-02 | 10:12 | 10:24"]!=1{t.Fatalf("slots=%v err=%v",s,e)}
}
func TestDetailMissingFlags(t *testing.T){
 raw:=`{"id":"d","schedule":[{"date":"2030-01-02","time":"10:12","docBusyName":"test","access":true}]}`
 if _,e:=parseDetail(strings.NewReader(raw),config{Kind:"test"},"d","","2030-01-02",time.Now());e==nil{t.Fatal("missing busy flag accepted")}
}

func TestRecordsDepartment(t *testing.T){
 var records []record
 if err:=json.Unmarshal([]byte(`[{"status":"Активный","doctor":{"department":"217"}},{"status":"Активный","doctor":{"department":"76"}}]`),&records);err!=nil{t.Fatal(err)}
 if checkRecords(records,"76")==nil{t.Fatal("active record not detected")}
 if err:=checkRecords(records[:1],"76");err!=nil{t.Fatal(err)}
 if checkRecords([]record{{Status:"Активный"}},"76")==nil{t.Fatal("missing department accepted")}
}
