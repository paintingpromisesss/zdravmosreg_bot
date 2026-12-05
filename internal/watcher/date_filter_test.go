package watcher

import (
 "testing"
)
func TestDateFilters(t *testing.T){
 before,e:=parseDateFilter("before","03.01.2030")
 if e!=nil||!before.valid(){t.Fatal(e)}
 if !before.matches("2030-01-02 | 23:59 | 00:00")||before.matches("2030-01-03 | 00:00 | 00:12"){t.Fatal("exclusive cutoff failed")}
 period,e:=parseDateFilter("range","2030-01-02 04.01.2030")
 if e!=nil||!period.valid(){t.Fatal(e)}
 for _,x:=range []struct{day string;want bool}{{"2030-01-01",false},{"2030-01-02",true},{"2030-01-04",true},{"2030-01-05",false}}{
  if period.matches(x.day+" | 12:00 | 12:12")!=x.want{t.Fatal(x)}
 }
 if _,e:=parseDateFilter("range","04.01.2030 02.01.2030");e==nil{t.Fatal("reversed range accepted")}
 if _,e:=parseDateFilter("before","31.02.2030");e==nil{t.Fatal("invalid date accepted")}
 if len(period.changes([]change{{Key:"2030-01-01 | 12:00 | 12:12",After:1},{Key:"2030-01-02 | 12:00 | 12:12",After:1}}))!=1{t.Fatal("wrong filtered changes")}
}
