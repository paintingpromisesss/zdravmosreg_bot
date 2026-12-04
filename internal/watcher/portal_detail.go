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
