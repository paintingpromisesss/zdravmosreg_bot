package watcher

import (
 "fmt"
 "strings"
 "time"
)

// An empty mode matches every date. Before is exclusive; range is inclusive.
type dateFilter struct{
 Mode string `json:"mode,omitempty"`
 From string `json:"from,omitempty"`
 To string `json:"to,omitempty"`
}
func parseDate(s string)(string,error){
 for _,format:=range []string{"02.01.2006","2006-01-02"}{
  if t,e:=time.ParseInLocation(format,strings.TrimSpace(s),msk);e==nil{return t.Format("2006-01-02"),nil}
 }
 return "",fmt.Errorf("укажи дату в формате ДД.ММ.ГГГГ")
}
func (f dateFilter) valid()bool{
 validDate:=func(s string)bool{t,e:=time.Parse("2006-01-02",s);return e==nil&&t.Format("2006-01-02")==s}
 switch f.Mode{
 case "":return f.From==""&&f.To==""
 case "before":return f.From==""&&validDate(f.To)
 case "range":return validDate(f.From)&&validDate(f.To)&&f.From<=f.To
 default:return false
 }
}
func parseDateFilter(mode,input string)(dateFilter,error){
 fields:=strings.Fields(strings.ReplaceAll(strings.ReplaceAll(input,"–"," "), "—"," "))
 if mode=="before"&&len(fields)==1{
  d,e:=parseDate(fields[0]);if e!=nil{return dateFilter{},e}
  return dateFilter{Mode:mode,To:d},nil
 }
 if mode=="range"&&len(fields)==2{
  from,e:=parseDate(fields[0]);if e!=nil{return dateFilter{},e}
  to,e:=parseDate(fields[1]);if e!=nil{return dateFilter{},e}
  if from>to{return dateFilter{},fmt.Errorf("начало периода позже конца")}
  return dateFilter{Mode:mode,From:from,To:to},nil
 }
 return dateFilter{},fmt.Errorf("введи %s",map[string]string{"before":"одну дату","range":"две даты через пробел"}[mode])
}
func (f dateFilter) matches(key string)bool{
 if f.Mode==""{return true}
 t,e:=slotTime(key);if e!=nil{return false}
 d:=t.In(msk).Format("2006-01-02")
 switch f.Mode{
 case "before":return d<f.To
 case "range":return d>=f.From&&d<=f.To
 }
 return false
}
func (f dateFilter) label()string{
 display:=func(s string)string{t,e:=time.Parse("2006-01-02",s);if e!=nil{return s};return t.Format("02.01.2006")}
 switch f.Mode{
 case "before":return "До "+display(f.To)+" (не включая)"
 case "range":return display(f.From)+" — "+display(f.To)+" (включительно)"
 default:return "Все даты"
 }
}
func (f dateFilter) changes(changes []change)[]change{
 var out []change
 for _,x:=range changes{if f.matches(x.Key){out=append(out,x)}}
 return out
}
