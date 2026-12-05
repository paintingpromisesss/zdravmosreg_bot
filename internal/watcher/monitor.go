package watcher

import (
 "context"
 "errors"
 "log"
 "net/http"
 "sync"
 "time"
)

// The scheduler owns portal requests. Telegram handlers only read snapshots
// or atomically update settings; no network I/O is performed under mu.
type monitor struct {
 mu sync.Mutex
 portalMu sync.Mutex
 base config
 client *http.Client
 state menuState
 notified snapshot
 next,lastFetch,blockedUntil time.Time
 lastErr string
 busy,manual bool
 wake chan struct{}
 notify func(config,snapshot,[]change)error
 onCheck func()
}
type monitorView struct {
 State menuState
 Config config
 Next time.Time
 LastErr string
 Busy bool
}
func newMonitor(c config,client *http.Client)(*monitor,error){
 s,e:=loadMenu(c);if e!=nil{return nil,e}
 if e=saveMenu(c,s);e!=nil{return nil,e}
 previous,e:=readState(c.State);if e!=nil{return nil,e}
 return &monitor{base:c,client:client,state:s,notified:previous,next:time.Now(),lastErr:"нет",wake:make(chan struct{},1)},nil
}
func (m *monitor) view()monitorView{
 m.mu.Lock();defer m.mu.Unlock()
 return monitorView{m.state,m.state.effective(m.base),m.next,m.lastErr,m.busy}
}
func (m *monitor) signal(){select{case m.wake<-struct{}{}:default:}}
func (m *monitor) earliest(now time.Time)time.Time{
 if t:=m.lastFetch.Add(time.Minute);t.After(now){now=t}
 if m.blockedUntil.After(now){now=m.blockedUntil}
 return now
}
func (m *monitor) update(fn func(*menuState)error)error{
 m.mu.Lock();defer m.mu.Unlock()
 before:=m.state
 candidate:=before
 if e:=fn(&candidate);e!=nil{return e}
 if e:=saveMenu(m.base,candidate);e!=nil{return e}
 m.state=candidate
 now:=time.Now()
 switch{
 case before.effective(m.base).scope()!=candidate.effective(m.base).scope(),before.Paused&&!candidate.Paused:
  m.next=m.earliest(now)
 case before.IntervalMinutes!=candidate.IntervalMinutes:
  m.next=m.earliest(now.Add(candidate.interval(m.base)))
 }
 if candidate.Paused&&!before.Paused{m.manual=false}
 m.signal()
 return nil
}
func (m *monitor) requestCheck()string{
 m.mu.Lock();defer m.mu.Unlock()
 now:=time.Now()
 if !m.state.effective(m.base).ready(){return "Сначала выбери специальность, врача и тип приёма."}
 if now.Before(m.blockedUntil){return "Портал временно ограничил запросы."}
 if m.busy{return "Проверка уже выполняется."}
 if now.Before(m.lastFetch.Add(time.Minute)){return "Повторная проверка доступна через минуту."}
 m.manual=true;m.next=now;m.signal()
 return "Проверка запущена."
}
func (m *monitor) run(ctx context.Context){
 for ctx.Err()==nil{
  m.mu.Lock()
  due:=m.state.effective(m.base).ready()&&(!m.state.Paused||m.manual)
  next:=m.earliest(m.next)
  ready:=due&&!time.Now().Before(next)
  m.mu.Unlock()
  if ready{m.check(ctx);continue}
  if !due{select{case <-ctx.Done():return;case <-m.wake:};continue}
  timer:=time.NewTimer(max(0,time.Until(next)))
  select{case <-ctx.Done():case <-m.wake:case <-timer.C:}
  timer.Stop()
 }
}
func (m *monitor) check(ctx context.Context){
 m.portalMu.Lock()
 m.mu.Lock()
 now:=time.Now()
 if !m.state.effective(m.base).ready()||(m.state.Paused&&!m.manual)||now.Before(m.earliest(m.next)){m.mu.Unlock();m.portalMu.Unlock();return}
 c:=m.state.effective(m.base)
 manual:=m.manual
 m.manual=false;m.busy=true;m.lastFetch=now
 m.mu.Unlock()
 current,err:=fetch(ctx,m.client,c)
 var changes []change
 m.mu.Lock()
 // Discard a result for a type that was changed during the network request.
 same:=c.scope()==m.state.effective(m.base).scope()
 if same&&err==nil{
  candidate:=m.state
  candidate.Events=append([]slotEvent(nil),candidate.Events...)
  candidate.observe(time.Now(),current)
  if e:=saveMenu(m.base,candidate);e!=nil{err=e}else{
   m.state=candidate
   if !candidate.Paused||manual{changes=candidate.Filter.changes(increases(m.notified,current))}
  }
 }
 deliver:=same&&err==nil&&(!m.state.Paused||manual)
 var backoff *retryError
 if errors.As(err,&backoff){m.blockedUntil=maxTime(m.blockedUntil,time.Now().Add(backoff.wait))}
 m.mu.Unlock()
 m.portalMu.Unlock()
 if deliver&&len(changes)>0&&m.notify!=nil{err=m.notify(c,current,changes)}
 m.mu.Lock()
 if deliver&&err==nil{
  if err=saveState(m.base.State,current);err==nil{m.notified=current;log.Printf("check OK; new matching slots=%d",len(changes))}
 }
 if err!=nil{
  m.lastErr=err.Error()
  log.Printf("check failed: %v",err)
  var retry *retryError
  if errors.As(err,&retry){m.blockedUntil=maxTime(m.blockedUntil,time.Now().Add(retry.wait))}
 }else if same{m.lastErr="нет"}
 if c.scope()!=m.state.effective(m.base).scope(){m.next=m.earliest(time.Now())}else{m.next=m.earliest(time.Now().Add(m.state.interval(m.base)))}
 m.busy=false
 m.mu.Unlock()
 if m.onCheck!=nil{m.onCheck()}
}
