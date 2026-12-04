package watcher

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

func formatSlots(s snapshot,now time.Time)string{
 keys:=make([]string,0,len(s.Counts))
 for k,n:=range s.Counts{if t,e:=slotTime(k);n>0&&e==nil&&t.After(now){keys=append(keys,k)}}
 sort.Strings(keys)
 if len(keys)==0{return "Свободных талонов в последнем снимке нет."}
 var b strings.Builder
 fmt.Fprintf(&b,"Свободные талоны: %d (МСК)\n",len(keys))
 for i,k:=range keys{if i==30{fmt.Fprintln(&b,"… остальные не показаны");break};fmt.Fprintln(&b,k)}
 return b.String()
}

func statusText(s menuState,c config,next time.Time,lastErr string)string{
 state:="Мониторинг включён";if s.Paused{state="Мониторинг на паузе"}
 mode:="Все новые";if s.Earlier{mode="Раньше текущей записи"}
 last:="Нет данных";if !s.LastAt.IsZero(){last=s.LastAt.In(msk).Format("02.01 15:04")}
 nextText:="—";if !s.Paused{nextText=next.In(msk).Format("02.01 15:04")}
 text:=fmt.Sprintf("%s\n\n%s · каждые %s\nУведомления: %s\nСвободно: %d\nПроверка: %s → %s (МСК)",c.Doctor,state,fmt.Sprintf("%d мин",int(s.interval(c)/time.Minute)),mode,len(availableKeys(s.Last,time.Now())),last,nextText)
 if env("BOOK_MODE","notify")=="auto"{text+="\nАвтозапись включена"}
 if _,e:=os.Stat(c.State+".booking-lock");e==nil{text+="\nЗапись заблокирована: проверь личный кабинет"}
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
func appointmentsText(records []record,c config)string{
 var lines []string
 for _,r:=range records{
  if normalize(r.Status)!="активный"{continue}
  if len(r.Date)<10{continue}
  name:=r.Doctor.Name
  if name==""{name="Специальность "+strings.Trim(string(r.Doctor.Department),"\"")}
  // Limit output; do not send policy, ticket, identifiers or verification codes.
  if len([]rune(name))>100{name=string([]rune(name)[:100])}
  lines=append(lines,r.Date[:10]+" "+r.Time+" — "+name)
 }
 sort.Strings(lines)
 if len(lines)==0{return "Активных записей в проверенном диапазоне нет."}
 if len(lines)>25{lines=append(lines[:25],"…")}
 return "Активные записи (МСК):\n"+strings.Join(lines,"\n")+"\nhttps://zdrav.mosreg.ru/appointments"
}
