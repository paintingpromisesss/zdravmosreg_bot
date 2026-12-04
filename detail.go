package main

import (
 "bytes"
 "context"
 "encoding/json"
 "errors"
 "fmt"
 "io"
 "log"
 "net/http"
 "net/url"
 "os"
 "path/filepath"
 "sort"
 "strings"
 "time"
)

const layout = "2006-01-02T15:04"
var msk = time.FixedZone("MSK",3*3600)

type detailResponse struct {
 ID string `json:"id"`
 LPU string `json:"lpu_code"`
 Schedule *[]struct {
  ID string `json:"id"`
  Date string `json:"date"`
  Time string `json:"time"`
  End string `json:"end_time"`
  Kind string `json:"docBusyName"`
  Busy *bool `json:"busy"`
  Access *bool `json:"access"`
 } `json:"schedule"`
}

func portalRequest(ctx context.Context, c config, method, path string, q url.Values, body io.Reader, account bool) (*http.Request,error) {
 u,err:=url.Parse(apiURL+path)
 if err!=nil { return nil,errors.New("invalid portal endpoint") }
 if q==nil { q=make(url.Values) }
 if c.Polis!="" { q.Set("number",c.Polis); q.Set("birthday",c.Birthday) }
 u.RawQuery=q.Encode()
 req,err:=http.NewRequestWithContext(ctx,method,u.String(),body)
 if err!=nil { return nil,errors.New("cannot construct portal request") }
 req.Header.Set("Accept","application/json")
 req.Header.Set("Content-Type","application/json")
 if method==http.MethodPost || method==http.MethodDelete { req.Header.Set("Origin","https://zdrav.mosreg.ru") }
 req.Header.Set("User-Agent","ZdravMosregWatcher/0.2")
 // Account authorization is attached by readRecords, after obtaining a valid session.
 if account && c.Auth == nil { return nil, errors.New("account session is not configured") }
 return req,nil
}

func portalDo(client *http.Client,req *http.Request,c config) (*http.Response,error) {
 resp,err:=client.Do(req)
 if err!=nil { return nil,errors.New("portal network request failed") }
 if resp.StatusCode==429 || resp.StatusCode==503 {
  wait:=c.Interval
  if t,e:=time.ParseDuration(resp.Header.Get("Retry-After")+"s");e==nil { wait=max(wait,t) } else if t,e:=http.ParseTime(resp.Header.Get("Retry-After"));e==nil { wait=max(wait,time.Until(t)) }
  resp.Body.Close()
  return nil,&retryError{wait:wait,msg:"portal rate limit or unavailable"}
 }
 return resp,nil
}

func parseDetail(r io.Reader,c config,doctorID,lpu,day string,now time.Time)(map[string]int,error){
 var d detailResponse
 if json.NewDecoder(r).Decode(&d)!=nil || d.Schedule==nil || d.ID!=doctorID || (lpu!="" && d.LPU!=lpu) {
  return nil,errors.New("unexpected detailed schedule or doctor identity")
 }
 slots:=map[string]int{}
 for _,s:=range *d.Schedule {
  if normalize(s.Kind)!=normalize(c.Kind){continue}
  if s.Busy==nil || s.Access==nil || len(s.Date)<10 || s.Date[:10]!=day {return nil,errors.New("invalid detailed appointment fields")}
  if *s.Busy || !*s.Access {continue}
  when,e:=time.ParseInLocation(layout,day+"T"+s.Time,msk)
  if e!=nil {return nil,errors.New("invalid slot time")}
  if !when.After(now){continue}
  slots[day+" | "+s.Time+" | "+s.End]=1
 }
 return slots,nil
}

func exactSchedule(ctx context.Context,client *http.Client,c config,summary snapshot)(snapshot,error){
 days:=map[string]bool{}
 for k,n:=range summary.Counts {if n>0 {days[strings.SplitN(k," | ",2)[0]]=true}}
 summary.Counts=map[string]int{}
 summary.Scope+="|exact-v2"
 ordered:=make([]string,0,len(days))
 for day:=range days {ordered=append(ordered,day)}
 sort.Strings(ordered)
 for _,day:=range ordered {
  req,err:=portalRequest(ctx,c,http.MethodGet,"/"+url.PathEscape(summary.DoctorID),url.Values{"day":{day}},nil,false)
  if err!=nil{return snapshot{},err}
  resp,err:=portalDo(client,req,c)
  if err!=nil{return snapshot{},err}
  if resp.StatusCode!=200 {resp.Body.Close();return snapshot{},fmt.Errorf("detail HTTP %d",resp.StatusCode)}
  slots,err:=parseDetail(io.LimitReader(resp.Body,4<<20),c,summary.DoctorID,summary.LPU,day,time.Now())
  resp.Body.Close()
  if err!=nil{return snapshot{},err}
  for k,n:=range slots {summary.Counts[k]=n}
 }
 return summary,nil
}

type bookingResult struct {
 EntryID string `json:"entry_id"`
 Ticket string `json:"ticket"`
 MessageCode json.RawMessage `json:"message_code"`
}

type record struct {
 ID string `json:"id"`
 Status string `json:"status"`
 Date string `json:"date_record"`
 Time string `json:"time_record"`
 Doctor struct{
  Department json.RawMessage `json:"department"`
  ID string `json:"id"`
  Name string `json:"displayName"`
 } `json:"doctor"`
}
func readRecords(ctx context.Context,client *http.Client,c config)([]record,error){
 now:=time.Now().In(msk)
 start:=now.AddDate(0,0,-1)
 end:=start.AddDate(0,0,30)
 q:=url.Values{"dateFrom":{start.Format("2006-01-02")},"dateTo":{end.Format("2006-01-02")}}
 if c.Auth==nil { return nil, &sessionError{msg:"account session is not configured; booking refused",rejected:true} }
 token,err:=c.Auth.authorization(ctx,client,false)
 if err!=nil{return nil,err}
 send:=func(token string)(*http.Response,error){
  req,err:=portalRequest(ctx,c,http.MethodGet,"/entry",q,nil,true)
  if err!=nil{return nil,err}
  req.Header.Set("Authorization",token)
  return portalDo(client,req,c)
 }
 resp,err:=send(token)
 if err!=nil{return nil,err}
 // Retry ONLY this read, once, after a fresh session. Never replay a booking POST.
 if (resp.StatusCode==401||resp.StatusCode==403) && c.Auth.seed!="" {
  resp.Body.Close()
  token,err=c.Auth.authorization(ctx,client,true)
  if err!=nil{return nil,err}
  resp,err=send(token)
  if err!=nil{return nil,err}
 }
 defer resp.Body.Close()
 if resp.StatusCode==401||resp.StatusCode==403{
  return nil,&sessionError{msg:fmt.Sprintf("existing records HTTP %d; booking refused",resp.StatusCode),rejected:true}
 }
 if resp.StatusCode!=200 {
  var er struct{ MessageCode json.RawMessage `json:"message_code"` }
  _=json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&er)
  // Only print an integer error code; never print medical/account data.
  var code int
  if json.Unmarshal(er.MessageCode,&code)!=nil {
   var s string
   if json.Unmarshal(er.MessageCode,&s)==nil { fmt.Sscanf(s,"%d",&code) }
  }
  return nil,fmt.Errorf("existing records HTTP %d; message_code=%d; Authorization configured=%t; booking refused",resp.StatusCode,code,token!="")
 }
 var records struct{Items *[]record `json:"items"`}
 if json.NewDecoder(io.LimitReader(resp.Body,4<<20)).Decode(&records)!=nil || records.Items==nil {return nil,errors.New("cannot validate existing bookings")}
 return *records.Items,nil
}
func activeCheck(ctx context.Context,client *http.Client,c config,selected time.Time)error{
 now:=time.Now().In(msk)
 if selected.In(msk).Format("2006-01-02")>now.AddDate(0,0,29).Format("2006-01-02"){return errors.New("selected day outside validated records range; booking refused")}
 records,err:=readRecords(ctx,client,c)
 if err!=nil{return err}
 return checkRecords(records,c.Department)
}
func checkRecords(records []record,department string)error{
 for _,r:=range records {
  if strings.TrimSpace(r.Status)==""{return errors.New("booking status missing; booking refused")}
  if normalize(r.Status)!="активный"{continue}
  dep:=strings.Trim(string(r.Doctor.Department),"\"")
  if dep=="" || dep=="null" {return errors.New("active booking has unknown specialty; booking refused")}
  if dep==department{return errors.New("active booking already exists for this specialty; booking refused")}
 }
 return nil
}
func listAppointments(ctx context.Context,c config)error{
 records,err:=readRecords(ctx,newClient(),c)
 if err!=nil{return err}
 active:=0
 for _,r:=range records{
  if normalize(r.Status)=="активный"{active++}
 }
 fmt.Printf("Records API OK; records: %d; active: %d\n",len(records),active)
 for _,r:=range records { if normalize(r.Status)=="активный" { fmt.Printf("%s | department=%q | id=%q\n",recordLabel(r),recordDepartment(r),r.ID) } }
 if err:=checkRecords(records,c.Department);err!=nil{
  fmt.Printf("Booking eligibility: %v\n",err)
 }else{fmt.Println("Booking eligibility: no active booking detected for configured department")}
 return nil
}

func validateMode(c config)error{
 switch env("BOOK_MODE","notify"){
 case "notify":return nil
 case "auto":
  if c.Polis==""{return errors.New("auto requires own policy credentials")}
  _,_,err:=bookWindow()
  if err!=nil{return err}
  return validateEmail()
 default:return errors.New("BOOK_MODE must be notify or auto")
 }
}
func validateEmail()error{
 switch env("BOOK_EMAIL_CONFIRM","0"){
 case "0":return nil
 case "1":
  if env("BOOK_EMAIL","")==""{return errors.New("BOOK_EMAIL required when email confirmation is enabled")}
  return nil
 default:return errors.New("BOOK_EMAIL_CONFIRM must be 0 or 1")
 }
}
func bookWindow()(time.Time,time.Time,error){
 a,e:=time.ParseInLocation(layout,env("BOOK_FROM",""),msk)
 b,f:=time.ParseInLocation(layout,env("BOOK_TO",""),msk)
 if e!=nil||f!=nil||b.Before(a){return a,b,errors.New("auto requires valid BOOK_FROM and BOOK_TO (YYYY-MM-DDTHH:MM, MSK)")}
 return a,b,nil
}
func slotTime(key string)(time.Time,error){
 parts:=strings.Split(key," | ")
 if len(parts)!=3{return time.Time{},errors.New("invalid slot")}
 return time.ParseInLocation(layout,parts[0]+"T"+parts[1],msk)
}

func attemptBooking(ctx context.Context,client *http.Client,c config,s snapshot,when time.Time)(bool,error){
 return attemptBookingWithNotice(ctx,client,c,s,when,true)
}
func attemptBookingWithNotice(ctx context.Context,client *http.Client,c config,s snapshot,when time.Time,notice bool)(bool,error){
 if c.Polis==""||s.LPU==""||s.DoctorID==""{return false,errors.New("missing policy or doctor identity")}
 if err:=validateEmail();err!=nil{return false,err}
 if err:=activeCheck(ctx,client,c,when);err!=nil{return false,err}
 // Revalidate the exact slot just before a state-changing request.
 day:=when.Format("2006-01-02")
 req,err:=portalRequest(ctx,c,http.MethodGet,"/"+url.PathEscape(s.DoctorID),url.Values{"day":{day}},nil,false)
 if err!=nil{return false,err}
 resp,err:=portalDo(client,req,c)
 if err!=nil{return false,err}
 if resp.StatusCode!=200{resp.Body.Close();return false,fmt.Errorf("slot recheck HTTP %d",resp.StatusCode)}
 slots,err:=parseDetail(io.LimitReader(resp.Body,4<<20),c,s.DoctorID,s.LPU,day,time.Now())
 resp.Body.Close()
 if err!=nil{return false,err}
 found:=false
 for key:=range slots {t,e:=slotTime(key);if e==nil&&t.Equal(when){found=true}}
 if !found{return false,errors.New("selected slot no longer available")}
 agree:=0;if env("BOOK_EMAIL_CONFIRM","0")=="1"{agree=1}
 body,_:=json.Marshal(map[string]any{"lpu_code":s.LPU,"doctor_id":s.DoctorID,"day":day,"time":when.Format("15:04"),"email":env("BOOK_EMAIL",""),"email_confirm_agree":agree})
 req,err=portalRequest(ctx,c,http.MethodPost,"/entry",nil,bytes.NewReader(body),false)
 if err!=nil{return false,err}
 // Reserve a persistent one-shot marker BEFORE sending the POST. Even a timeout
 // could mean the server booked successfully. Never retry a mutation automatically.
 marker:=c.State+".booking-lock"
 if err=os.MkdirAll(filepath.Dir(marker),0700);err!=nil{return false,err}
 lock,err:=os.OpenFile(marker,os.O_CREATE|os.O_EXCL|os.O_WRONLY,0600)
 if err!=nil{return true,errors.New("booking lock exists or could not be created; inspect state")}
 _,err=fmt.Fprintln(lock,"booking attempt: "+when.Format(layout))
 if err==nil{err=lock.Sync()}
 closeErr:=lock.Close()
 if err!=nil||closeErr!=nil{return true,errors.New("cannot persist booking lock; no POST sent")}
 resp,err=portalDo(client,req,c)
 if err!=nil{return true,errors.New("booking outcome unknown; inspect portal manually; no retry")}
 defer resp.Body.Close()
 var result bookingResult
 if json.NewDecoder(io.LimitReader(resp.Body,1<<20)).Decode(&result)!=nil{return true,errors.New("booking response invalid; inspect portal; no retry")}
 if resp.StatusCode!=200||result.EntryID==""||result.Ticket=="" {
  if strings.Trim(string(result.MessageCode),"\"")=="4008"{return true,errors.New("portal rejected booking: active specialty booking (4008)")}
  return true,fmt.Errorf("booking not confirmed (HTTP %d); inspect portal; no retry",resp.StatusCode)
 }
 log.Printf("booking confirmed: %s MSK",when.Format(layout))
 if notice&&c.Token!=""&&c.Chat!=""{
  if err=notify(ctx,client,c,"Запись подтверждена порталом: "+c.Doctor+"\n"+when.Format(layout)+" МСК\nПроверьте запись в личном кабинете.");err!=nil{log.Print("booking confirmed but Telegram delivery failed")}
 }
 return true,nil
}

func autoBook(ctx context.Context,client *http.Client,c config,s snapshot)(bool,error){
 if _,err:=os.Stat(c.State+".booking-lock");err==nil{return true,errors.New("booking lock present; inspect portal before rearming")}else if !os.IsNotExist(err){return true,errors.New("cannot inspect booking lock")}
 from,to,err:=bookWindow()
 if err!=nil{return true,err}
 keys:=make([]string,0,len(s.Counts));for k,n:=range s.Counts{if n>0{keys=append(keys,k)}}
 sort.Strings(keys)
 for _,k:=range keys{
  when,e:=slotTime(k)
  if e!=nil||when.Before(from)||when.After(to){continue}
  return attemptBooking(ctx,client,c,s,when)
 }
 return false,nil
}

// Explicit booking may be used again after a confirmed outcome. Keep ambiguous
// outcomes and old markers blocked; never rearm automatic booking here.
func manualAttemptBooking(ctx context.Context,client *http.Client,c config,s snapshot,when time.Time)error{
 if !validSlotSnapshot(c,s)||!when.After(time.Now()){return errors.New("selected slot or doctor identity is invalid")}
 handled,e:=attemptBookingWithNotice(ctx,client,c,s,when,false)
 if e!=nil{return e}
 if !handled{return errors.New("booking was not attempted")}
 if env("BOOK_MODE","notify")!="notify"{return nil}
 records,e:=readRecords(ctx,client,c)
 if e!=nil{return fmt.Errorf("portal confirmed booking, but verification failed; booking lock retained: %w",e)}
 if e=verifyBooked(records,c,s,when);e!=nil{return fmt.Errorf("%w; booking lock retained",e)}
 marker:=c.State+".booking-lock"
 b,e:=os.ReadFile(marker)
 if e!=nil||string(b)!="booking attempt: "+when.Format(layout)+"\n"{return errors.New("booking confirmed, but lock differs; inspect state")}
 if e=os.Remove(marker);e!=nil{return errors.New("booking confirmed, but lock could not be removed")}
 return nil
}

func manualBook(ctx context.Context,c config,value string)error{
 when,err:=time.ParseInLocation(layout,value,msk)
 if err!=nil||!when.After(time.Now()){return errors.New("specify a future slot YYYY-MM-DDTHH:MM (MSK)")}
 client:=newClient()
 s,err:=fetch(ctx,client,c)
 if err!=nil{return err}
 for k:=range s.Counts{
  t,e:=slotTime(k)
  if e==nil&&t.Equal(when){
   if err:=manualAttemptBooking(ctx,client,c,s,when);err!=nil{return err}
   if c.Token!=""&&c.Chat!=""{_ = notify(ctx,client,c,"Запись подтверждена: "+c.Doctor+"\n"+when.Format(layout)+" МСК")}
   return nil
  }
 }
 return errors.New("requested exact slot not available")
}
