package watcher

import (
 "errors"
 "fmt"
 "time"
)
func statusText(s menuState,c config,next time.Time,lastErr string)string{
 state:="Мониторинг включён";if s.Paused{state="Мониторинг на паузе"}
 last:="Нет данных";if !s.LastAt.IsZero(){last=s.LastAt.In(msk).Format("02.01 15:04")}
 nextText:="—";if !s.Paused{nextText=next.In(msk).Format("02.01 15:04")}
 keys:=availableKeys(s.Last,time.Now())
 count:=0;for _,k:=range keys{if s.Filter.matches(k){count++}}
 text:=fmt.Sprintf("%s\n\n%s · каждые %d мин\nУведомления: %s\nСвободно: %d (по фильтру: %d)\nПроверка: %s → %s (МСК)",c.Doctor,state,int(s.interval(c)/time.Minute),s.Filter.label(),len(keys),count,last,nextText)
 if lastErr!="нет"{text+="\nПоследняя ошибка: "+uiError(errors.New(lastErr))}
 return text
}
func statsText(s menuState)string{
 total:=0;best:=0
 for h,n:=range s.Hours{total+=n;if n>s.Hours[best]{best=h}}
 text:=fmt.Sprintf("Статистика\n\nПроверок: %d\nНовых талонов: %d\nСобытий в истории: %d",s.Samples,total,len(s.Events))
 if total>0{text+=fmt.Sprintf("\nПик: %02d:00–%02d:59 МСК (%d)",best,best,s.Hours[best])}
 return text+"\n\nВремя обнаружения, не публикации."
}
