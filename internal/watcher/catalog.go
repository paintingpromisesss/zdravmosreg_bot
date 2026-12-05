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
 "strconv"
 "time"
)
const departmentsURL="https://zdrav.mosreg.ru/api/v2/emias/iemk/departments"
type department struct{ID string `json:"id"`;Title string `json:"title"`}
type catalogDoctor struct{ID,Name,LPU,Facility string;Types []string}
func readDepartments(r io.Reader)([]department,error){
 var raw struct{Items *[]department `json:"items"`}
 if json.NewDecoder(r).Decode(&raw)!=nil||raw.Items==nil{return nil,errors.New("unexpected department list")}
 out:=[]department{};seen:=map[string]bool{}
 for _,d:=range *raw.Items{
  if d.ID==""||strings.TrimSpace(d.Title)==""||seen[d.ID]{continue}
  seen[d.ID]=true;out=append(out,d)
 }
 sort.Slice(out,func(i,j int)bool{return normalize(out[i].Title)<normalize(out[j].Title)})
 return out,nil
}
func readDoctors(r io.Reader)([]catalogDoctor,error){
 var raw wireResponse
 if json.NewDecoder(r).Decode(&raw)!=nil||raw.Items==nil{return nil,errors.New("unexpected doctor list")}
 out:=[]catalogDoctor{};seen:=map[string]bool{}
 for _,item:=range *raw.Items{
  for _,d:=range item.Doctors{
   lpu:=d.LPU;if lpu==""{lpu=item.LPU}
   if d.ID==""||lpu==""||strings.TrimSpace(d.Name)==""{continue}
   key:=d.ID+"\x00"+lpu
   if seen[key]{continue};seen[key]=true
   x:=catalogDoctor{ID:d.ID,Name:d.Name,LPU:lpu,Facility:strings.Trim(strings.TrimSpace(item.Facility.Name+" · "+item.Facility.Address)," ·")}
   if d.Schedule!=nil{for _,b:=range *d.Schedule{n:=strings.TrimSpace(b.Type.Name);if n!=""&&!hasType(x.Types,n){x.Types=append(x.Types,n)}}}
   sort.Strings(x.Types);out=append(out,x)
  }
 }
 sort.Slice(out,func(i,j int)bool{
  a,b:=normalize(out[i].Name),normalize(out[j].Name);if a!=b{return a<b};if out[i].LPU!=out[j].LPU{return out[i].LPU<out[j].LPU};return out[i].ID<out[j].ID
 })
 return out,nil
}
func catalogResponse(ctx context.Context,client *http.Client,c config,endpoint string,q url.Values)(*http.Response,error){
 req,e:=portalGET(ctx,c,endpoint,q);if e!=nil{return nil,e}
 resp,e:=portalDo(client,req,c);if e!=nil{return nil,e}
 if resp.StatusCode!=http.StatusOK{resp.Body.Close();return nil,fmt.Errorf("catalog HTTP %d",resp.StatusCode)}
 return resp,nil
}
func fetchDepartments(ctx context.Context,client *http.Client,c config)([]department,error){
 resp,e:=catalogResponse(ctx,client,c,departmentsURL,nil);if e!=nil{return nil,e};defer resp.Body.Close()
 return readDepartments(io.LimitReader(resp.Body,4<<20))
}
func fetchDoctors(ctx context.Context,client *http.Client,c config,dept string)([]catalogDoctor,error){
 if dept==""{return nil,errors.New("select a specialty")}
 resp,e:=catalogResponse(ctx,client,c,apiURL,url.Values{"departmentId":{dept},"days":{strconv.Itoa(scheduleDays)}})
 if e!=nil{return nil,e};defer resp.Body.Close()
 return readDoctors(io.LimitReader(resp.Body,16<<20))
}
func (m *monitor) catalog(fn func(config)error)error{
 if !m.portalMu.TryLock(){return errors.New("portal busy")}
 defer m.portalMu.Unlock()
 m.mu.Lock()
 if time.Now().Before(m.blockedUntil){m.mu.Unlock();return errors.New("portal backoff")}
 c:=m.state.effective(m.base)
 m.mu.Unlock()
 e:=fn(c)
 var re *retryError
 if errors.As(e,&re){
  m.mu.Lock();m.blockedUntil=maxTime(m.blockedUntil,time.Now().Add(re.wait));m.mu.Unlock();m.signal()
 }
 return e
}
func maxTime(a,b time.Time)time.Time{if b.After(a){return b};return a}
func catalogError(e error)string{
 if e==nil{return ""}
 if e.Error()=="portal busy"{return "Сейчас проверяется расписание. Попробуй чуть позже."}
 return uiError(e)
}
