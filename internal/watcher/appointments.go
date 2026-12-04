package watcher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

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
