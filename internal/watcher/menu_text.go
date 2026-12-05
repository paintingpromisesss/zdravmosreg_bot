package watcher

import (
 "errors"
 "fmt"
 "time"
)
func statusText(s menuState,c config,next time.Time,lastErr string)string{
 if !c.ready(){
  specialty:=c.DepartmentName;if specialty==""{specialty="Не выбрана"}
  doctor:=c.Doctor;if doctor==""{doctor="Не выбран"}
  kind:=c.Kind;if kind==""{kind="Не выбран"}
  return fmt.Sprintf("Настройка мониторинга\n\nСпециальность: %s\nВрач: %s\nТип приёма: %s\n\nВыбери недостающие параметры в настройках.",specialty,doctor,kind)
 }
 state:="Мониторинг включён";if s.Paused{state="Мониторинг на паузе"}
 last:="Нет данных";if !s.LastAt.IsZero(){last=s.LastAt.In(msk).Format("02.01 15:04")}
 nextText:="—";if !s.Paused{nextText=next.In(msk).Format("02.01 15:04")}
 var keys []string
 if validSlotSnapshot(c,s.Last){keys=availableKeys(s.Last,time.Now())}else{last="Нет данных для выбранного типа"}
 count:=0;for _,k:=range keys{if s.Filter.matches(k){count++}}
 text:=fmt.Sprintf("%s\n%s\n\n%s · каждые %d мин\nУведомления: %s\nСвободно: %d (по фильтру: %d)\nПроверка: %s → %s (МСК)",c.Doctor,c.Kind,state,int(s.interval(c)/time.Minute),s.Filter.label(),len(keys),count,last,nextText)
 if validSlotSnapshot(c,s.Last)&&len(s.Last.Types)>0&&!hasType(s.Last.Types,c.Kind){text+="\nВыбранного типа сейчас нет в расписании."}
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
