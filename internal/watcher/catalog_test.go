package watcher

import(
 "context"
 "net/http"
 "path/filepath"
 "strings"
 "testing"
)
func TestCatalogReadOnly(t *testing.T){
 c:=config{Polis:"123",Birthday:"2000-01-01"}
 calls:=0
 client:=&http.Client{Transport:roundTripFunc(func(r *http.Request)(*http.Response,error){
  calls++
  if r.Method!="GET"||r.Header.Get("Authorization")!=""||r.URL.Query().Get("number")!="123"{t.Fatal("unexpected catalog request")}
  switch r.URL.Path{
  case "/api/v2/emias/iemk/departments":return response(200,`{"items":[{"id":"76","title":"Терапия"},{"id":"17","title":"Дерматовенерология"}]}`),nil
  case "/api/v2/emias/iemk/doctors":
   if r.URL.Query().Get("departmentId")!="76"||r.URL.Query().Get("days")!="21"{t.Fatal("wrong query")}
   return response(200,`{"items":[{"lpu_code":"a","lpu":{"name":"Clinic A","address":"Street A"},"doctors":[{"id":"x","displayName":"Test Doctor","schedule":[{"docBusyType":{"name":"Приём"}}]}]},{"lpu_code":"b","doctors":[{"id":"y","displayName":"Test Doctor","schedule":[]}]}]}`),nil
  default:t.Fatalf("unexpected path %s",r.URL.Path);return nil,nil
  }
 })}
 deps,e:=fetchDepartments(context.Background(),client,c);if e!=nil||len(deps)!=2||deps[1].ID!="76"{t.Fatal("bad departments",e)}
 docs,e:=fetchDoctors(context.Background(),client,c,"76");if e!=nil||len(docs)!=2||docs[0].ID!="x"||docs[0].LPU!="a"||len(docs[0].Types)!=1||!strings.Contains(docs[0].Facility,"Street A")||calls!=2{t.Fatal("bad doctors",e)}
}
func TestSelectionPersistsAndRequiresType(t *testing.T){
 c:=config{State:filepath.Join(t.TempDir(),"state.json")}
 m,e:=newMonitor(c,newClient());if e!=nil{t.Fatal(e)}
 if m.view().Config.ready(){t.Fatal("unconfigured monitor ready")}
 if e=m.update(func(s *menuState)error{s.selectDepartment(department{ID:"76",Title:"Терапия"});s.selectDoctor(catalogDoctor{ID:"x",Name:"Test",LPU:"a",Types:[]string{"visit"}});return nil});e!=nil{t.Fatal(e)}
 if m.view().Config.ready(){t.Fatal("monitor ready without type")}
 if e=m.update(func(s *menuState)error{s.AppointmentType="visit";return nil});e!=nil{t.Fatal(e)}
 v:=m.view();if !v.Config.ready()||v.Config.DoctorID!="x"{t.Fatal("not configured")}
 loaded,e:=loadMenu(c);if e!=nil||!loaded.effective(c).ready(){t.Fatal("target not saved")}
 loaded.selectDepartment(department{ID:"17",Title:"Other"})
 if loaded.effective(c).ready()||loaded.AppointmentType!=""||loaded.Target.DoctorID!=""{t.Fatal("old selection retained")}
}
func TestScheduleUsesIDNotName(t *testing.T){
 raw:=`{"items":[{"lpu_code":"a","doctors":[{"id":"x","displayName":"Same","schedule":[]},{"id":"y","displayName":"Same","schedule":[]}]}]}`
 c:=config{Doctor:"Same",DoctorID:"y",LPU:"a",Department:"76",Kind:"visit"}
 s,e:=parseSchedule(strings.NewReader(raw),c,"2030-01-01")
 if e!=nil||s.DoctorID!="y"{t.Fatal("doctor not selected by exact identity")}
}
