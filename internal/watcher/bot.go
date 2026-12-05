package watcher

import (
 "context"
 "errors"
 "log"
 "net/http"
 "strconv"
 "strings"
 "time"
 tele "gopkg.in/telebot.v3"
)

// Telebot's LongPoller immediately retries errors. Delay failed polling
// requests at the transport boundary; never log URLs or bot credentials.
type pollingTransport struct{base http.RoundTripper}
func (t pollingTransport) RoundTrip(r *http.Request)(*http.Response,error){
 resp,err:=t.base.RoundTrip(r)
 if strings.HasSuffix(r.URL.Path,"/getUpdates")&&(err!=nil||resp==nil||resp.StatusCode!=200){
  log.Print("Telegram polling failed")
  select{case <-r.Context().Done():case <-time.After(5*time.Second):}
 }
 return resp,err
}
func runMenu(ctx context.Context,client *http.Client,c config)error{
 owner,e:=strconv.ParseInt(c.Chat,10,64)
 if e!=nil||owner<=0{return errors.New("TELEGRAM_CHAT_ID must be your private Telegram chat ID")}
 m,e:=newMonitor(c,client);if e!=nil{return e}
 // Retry initialization without exposing token-bearing transport errors.
 var b *tele.Bot
 for ctx.Err()==nil{
  tgClient:=&http.Client{Timeout:25*time.Second,Transport:pollingTransport{http.DefaultTransport},CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
  b,e=tele.NewBot(tele.Settings{Token:c.Token,Client:tgClient,Synchronous:true,Poller:&tele.LongPoller{Timeout:10*time.Second,AllowedUpdates:[]string{"message","callback_query"}},OnError:func(error,tele.Context){log.Print("Telegram handler failed")}})
  if e==nil{break}
  log.Print("Telegram initialization failed; retrying")
  select{case <-ctx.Done():return nil;case <-time.After(10*time.Second):}
 }
 if ctx.Err()!=nil{return nil}
 ui:=&screen{bot:b,chat:&tele.Chat{ID:owner,Type:tele.ChatPrivate},monitor:m}
 h:=&handler{ui:ui,monitor:m,owner:owner}
 h.register(b)
 m.notify=ui.notify
 m.onCheck=h.checkFinished
 _ = b.SetCommands([]tele.Command{{Text:"menu",Description:"Меню"},{Text:"slots",Description:"Свободные талоны"},{Text:"settings",Description:"Настройки"}})
 done:=make(chan struct{})
 go func(){defer close(done);m.run(ctx)}()
 go func(){<-ctx.Done();b.Stop()}()
 log.Print("watcher started; Telegram handlers and portal scheduler separated")
 b.Start()
 <-done
 return nil
}
