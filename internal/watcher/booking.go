package watcher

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

type bookingResult struct {
 EntryID string `json:"entry_id"`
 Ticket string `json:"ticket"`
 MessageCode json.RawMessage `json:"message_code"`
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
