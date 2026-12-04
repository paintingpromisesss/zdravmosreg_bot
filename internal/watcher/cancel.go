package watcher

import (
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "net/http"
 "net/url"
 "regexp"
 "strings"
 "time"
)

// The portal's record ID is distinct from the doctor ID and ticket number.
// Refuse URL delimiters, escaping and unbounded identifiers.
var recordIDPattern=regexp.MustCompile("^[A-Za-z0-9_-]{1,160}$")

func recordDepartment(r record)string{return strings.Trim(string(r.Doctor.Department),"\"")}
func recordLabel(r record)string{
 date:=r.Date
 if len(date)>=10{date=date[:10]}
 return fmt.Sprintf("%s %s МСК — %s",date,r.Time,r.Doctor.Name)
}
func selectCancelable(records []record,id string,now time.Time)(record,error){
 if !recordIDPattern.MatchString(id){return record{},errors.New("invalid appointment ID")}
 var selected record
 matches:=0
 for _,r:=range records{if r.ID==id{selected=r;matches++}}
 if matches!=1{return record{},errors.New("appointment ID not uniquely present in own records")}
 if normalize(selected.Status)!="активный"{return record{},errors.New("appointment is not active")}
 if len(selected.Date)<10||selected.Doctor.ID==""||strings.TrimSpace(selected.Doctor.Name)==""||recordDepartment(selected)==""||recordDepartment(selected)=="null"{return record{},errors.New("appointment identity incomplete")}
 when,e:=time.ParseInLocation(layout,selected.Date[:10]+"T"+selected.Time,msk)
 if e!=nil||!when.After(now){return record{},errors.New("appointment is not a valid future record")}
 return selected,nil
}
func sameRecord(a,b record)bool{
 return a.ID==b.ID&&a.Doctor.ID==b.Doctor.ID&&a.Date==b.Date&&a.Time==b.Time&&recordDepartment(a)==recordDepartment(b)
}
func verifyCancelled(records []record,id string)bool{
 for _,r:=range records{
  if r.ID==id{
   status:=normalize(r.Status)
   // Do not infer success from an unknown or missing status.
   if status!="отменен"&&status!="отменена"&&status!="отменено"&&status!="отмененный"{return false}
  }
 }
 return true
}
func cancelAppointment(ctx context.Context,client *http.Client,c config,expected record)error{
 if c.Polis==""||c.Birthday==""{return errors.New("own policy and birthday required")}
 if env("BOOK_MODE","notify")!="notify"{return errors.New("disable auto booking before cancellation")}
 // Fresh authorized lookup, never trust cached or arbitrary external record IDs.
 records,e:=readRecords(ctx,client,c);if e!=nil{return e}
 selected,e:=selectCancelable(records,expected.ID,time.Now());if e!=nil{return e}
 if !sameRecord(selected,expected){return errors.New("appointment changed; cancellation refused")}
 req,e:=portalRequest(ctx,c,http.MethodDelete,"/entry/"+url.PathEscape(selected.ID),nil,nil,false)
 if e!=nil{return e}
 // HAR: DELETE with policy query, no Authorization or JSON body.
 // Exactly one explicit mutation; no automatic replay.
 resp,e:=portalDo(client,req,c)
 if e!=nil{return fmt.Errorf("cancellation outcome unknown; inspect portal, do not retry blindly: %w",e)}
 var result struct{
  Code int `json:"code"`
  MessageCode json.RawMessage `json:"message_code"`
 }
 decodeErr:=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&result)
 resp.Body.Close()
 if resp.StatusCode!=200||decodeErr!=nil||result.Code!=200||strings.Trim(string(result.MessageCode),"\"")!="2000"{
  return fmt.Errorf("cancellation not confirmed (HTTP %d); inspect portal, no automatic retry",resp.StatusCode)
 }
 after,e:=readRecords(ctx,client,c)
 if e!=nil{return fmt.Errorf("portal accepted cancellation, but follow-up GET failed; inspect portal: %w",e)}
 if !verifyCancelled(after,selected.ID){return errors.New("portal accepted cancellation, but record status is not yet confirmed; inspect portal")}
 return nil
}
func manualCancel(ctx context.Context,c config,id string,confirm bool)error{
 client:=newClient()
 records,e:=readRecords(ctx,client,c);if e!=nil{return e}
 selected,e:=selectCancelable(records,id,time.Now());if e!=nil{return e}
 // The CLI scope is an additional guard against choosing the wrong appointment.
 if normalize(selected.Doctor.Name)!=normalize(c.Doctor)||recordDepartment(selected)!=c.Department{
  return errors.New("record does not match configured DOCTOR_NAME and DEPARTMENT_ID; cancellation refused")
 }
 fmt.Printf("Selected: %s | department=%q | id=%q\n",recordLabel(selected),recordDepartment(selected),selected.ID)
 if !confirm{fmt.Println("Preview only; repeat with -confirm-cancel to cancel.");return nil}
 if e:=cancelAppointment(ctx,client,c,selected);e!=nil{return e}
 fmt.Println("Cancellation confirmed by portal and records API.")
 // Never clear the booking lock automatically: it may refer to another booking.
 return nil
}
