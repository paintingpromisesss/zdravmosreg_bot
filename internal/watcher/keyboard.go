package watcher

import (
 "net/url"
 "crypto/sha256"
 "encoding/hex"
 "strconv"
 tele "gopkg.in/telebot.v3"
)

const(
 cbHome="nav:home"
 cbCheck="nav:check"
 cbSlots="nav:slots"
 cbStats="nav:stats"
 cbSettings="nav:settings"
 cbPause="nav:pause"
 cbResume="nav:resume"
 cbTypes="nav:types"
 cbDepartments="nav:departments"
 cbDoctors="nav:doctors"
 cbRefreshDepartments="nav:refresh-departments"
 cbRefreshDoctors="nav:refresh-doctors"
 cbSearchDoctor="nav:search-doctor"
 cbClearSearch="nav:clear-search"
 cbRefreshTypes="nav:refresh-types"
 cbInterval="nav:interval"
 cbFilter="nav:filter"
 cbAll="nav:all"
 cbBefore="nav:before"
 cbRange="nav:range"
)
func btn(text,data string)tele.InlineButton{return tele.InlineButton{Text:text,Data:data}}
func selected(text string,on bool)string{if on{return "✓ "+text};return text}
func keyboard(rows ...[]tele.InlineButton)*tele.ReplyMarkup{return &tele.ReplyMarkup{InlineKeyboard:rows}}
func row(buttons ...tele.InlineButton)[]tele.InlineButton{return buttons}
func homeKeyboard(paused bool)*tele.ReplyMarkup{
 pause:=btn("Пауза",cbPause);if paused{pause=btn("Возобновить",cbResume)}
 return keyboard(row(btn("Талоны",cbSlots),btn("Проверить сейчас",cbCheck)),row(btn("Статистика",cbStats),pause),row(btn("Настройки",cbSettings)))
}
func settingsKeyboard()*tele.ReplyMarkup{
 return keyboard(row(btn("Специальность",cbDepartments)),row(btn("Врач",cbDoctors)),row(btn("Тип приёма",cbTypes)),row(btn("Интервал проверок",cbInterval)),row(btn("Фильтр дат",cbFilter)),row(btn("Назад",cbHome)))
}
func intervalKeyboard(n int)*tele.ReplyMarkup{
 choice:=func(v int)tele.InlineButton{return btn(selected(strconv.Itoa(v)+" мин",n==v),"nav:"+strconv.Itoa(v))}
 return keyboard(row(choice(5),choice(10)),row(choice(15),choice(30)),row(btn("Назад",cbSettings)))
}
func filterKeyboard(f dateFilter)*tele.ReplyMarkup{
 return keyboard(row(btn(selected("Все даты",f.Mode==""),cbAll)),row(btn(selected("До даты",f.Mode=="before"),cbBefore),btn(selected("Период",f.Mode=="range"),cbRange)),row(btn("Назад",cbSettings)))
}
func backKeyboard(data string)*tele.ReplyMarkup{return keyboard(row(btn("Назад",data)))}
func portalButton(c config)tele.InlineButton{return tele.InlineButton{Text:"Открыть портал",URL:portalURL+"?departmentId="+url.QueryEscape(c.Department)}}
func slotsKeyboard(c config,page,pages int)*tele.ReplyMarkup{
 var rows [][]tele.InlineButton
 var nav []tele.InlineButton
 if page>0{nav=append(nav,btn("‹","page:"+strconv.Itoa(page-1)))}
 if page+1<pages{nav=append(nav,btn("›","page:"+strconv.Itoa(page+1)))}
 if len(nav)>0{rows=append(rows,nav)}
 rows=append(rows,row(portalButton(c)),row(btn("Проверить",cbCheck),btn("Меню",cbHome)))
 return keyboard(rows...)
}

func typeButtons(types []string,current string)(map[string]string,[][]tele.InlineButton){
 choices:=make(map[string]string)
 var rows [][]tele.InlineButton
 for _,kind:=range types{
  hash:=sha256.Sum256([]byte(normalize(kind)))
  id:="type:"+hex.EncodeToString(hash[:16])
  choices[id]=kind
  rows=append(rows,row(btn(selected(kind,normalize(kind)==normalize(current)),id)))
 }
 return choices,rows
}
