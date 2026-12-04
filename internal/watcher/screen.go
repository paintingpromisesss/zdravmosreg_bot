package watcher

import (
 "context"
 "errors"
 "net/http"
 "strings"
 "time"
)

var errScreenMissing=errors.New("Telegram screen no longer editable")
func navButton(label,id string)inlineButton{return inlineButton{Text:label,Data:"nav:"+id}}
func navCommand(data string)(string,bool){
 commands:=map[string]string{
  "nav:home":"Меню","nav:check":"Проверить сейчас","nav:slots":"Свободные талоны","nav:records":"Мои записи",
  "nav:pause":"Пауза","nav:resume":"Возобновить","nav:stats":"Статистика","nav:settings":"Настройки",
  "nav:all":"Все новые талоны","nav:earlier":"Только раньше записи","nav:5":"5 мин","nav:10":"10 мин",
  "nav:15":"15 мин","nav:30":"30 мин","nav:collapse":"Свернуть",
 }
 cmd,ok:=commands[data];return cmd,ok
}
func backRows()[][]inlineButton{
 return [][]inlineButton{{navButton("Мои записи","records"),navButton("Талоны","slots")},{navButton("Меню","home")}}
}
func homeRows(paused bool)[][]inlineButton{
 pause:=navButton("Пауза","pause");if paused{pause=navButton("Возобновить","resume")}
 return [][]inlineButton{{navButton("Талоны","slots"),navButton("Мои записи","records")},{navButton("Проверить","check"),pause},{navButton("Статистика","stats"),navButton("Настройки","settings")},{navButton("Свернуть","collapse")}}
}
func selected(label string,on bool)string{if on{return "✓ "+label};return label}
func settingsRows(s menuState,c config)[][]inlineButton{
 n:=s.interval(c)/time.Minute
 return [][]inlineButton{
  {navButton(selected("Все новые",!s.Earlier),"all"),navButton(selected("Раньше записи",s.Earlier),"earlier")},
  {navButton(selected("5 мин",n==5),"5"),navButton(selected("10 мин",n==10),"10")},
  {navButton(selected("15 мин",n==15),"15"),navButton(selected("30 мин",n==30),"30")},
  {navButton("Меню","home")},
 }
}
func (a *inlineActions) show(ctx context.Context,client *http.Client,c config,msg string,rows [][]inlineButton)error{
 if rows==nil{rows=[][]inlineButton{}}
 id:=a.targetID
 if id==0{id=a.panelID}
 edit:=func(id int64)error{
  return tgCall(ctx,client,c,"editMessageText",map[string]any{"chat_id":c.Chat,"message_id":id,"text":msg,"reply_markup":map[string]any{"inline_keyboard":rows},"link_preview_options":map[string]any{"is_disabled":true}},nil)
 }
 if id>0{
  e:=edit(id)
  if e==nil{return nil}
  // A failed callback edit must not create another message or permit a mutation.
  if a.targetID!=0||!errors.Is(e,errScreenMissing){return e}
 }
 // Telegram only supports editing messages without markup or with inline markup.
 // Remove a legacy reply keyboard once, then create an editable inline panel.
 var migration,sent struct{ID int64 `json:"message_id"`}
 if a.panelID==0{
  if e:=tgCall(ctx,client,c,"sendMessage",map[string]any{"chat_id":c.Chat,"text":"Меню теперь в сообщении ниже.","reply_markup":map[string]any{"remove_keyboard":true}},&migration);e!=nil{return e}
 }
 if e:=tgCall(ctx,client,c,"sendMessage",map[string]any{"chat_id":c.Chat,"text":msg,"reply_markup":map[string]any{"inline_keyboard":rows},"link_preview_options":map[string]any{"is_disabled":true}},&sent);e!=nil{return e}
 if sent.ID<=0{return errors.New("invalid panel message ID")}
 a.panelID=sent.ID
 if a.onPanel!=nil{a.onPanel(sent.ID)}
 return nil
}
func uiError(e error)string{
 if e==nil{return ""}
 msg:=e.Error()
 switch{
 case strings.Contains(msg,"active booking already exists"):return "Уже есть запись по этой специальности."
 case strings.Contains(msg,"no longer available"):return "Талон уже недоступен."
 case strings.Contains(msg,"booking lock"):return "Запись заблокирована. Проверь личный кабинет."
 case strings.Contains(msg,"refresh suspended"):return "Сессия отклонена порталом. Подробности в логах."
 case strings.Contains(msg,"authorization")||strings.Contains(msg,"session"):return "Не удалось проверить авторизацию."
 case strings.Contains(msg,"rate limit")||strings.Contains(msg,"backoff"):return "Портал временно ограничил запросы."
 case strings.Contains(msg,"confirmed")||strings.Contains(msg,"outcome unknown"):return "Результат не удалось проверить."
 default:return "Не удалось выполнить запрос."
 }
}
