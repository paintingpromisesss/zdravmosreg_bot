package watcher

import "strings"

func hasType(types []string,kind string)bool{
 for _,t:=range types{if normalize(t)==normalize(kind){return true}}
 return false
}

// Ignore the type only when displaying the list for the same doctor.
func typesForDoctor(c config,s snapshot)[]string{
 if !sameDoctorScope(c,s){return nil}
 return s.Types
}
func sameDoctorScope(c config,s snapshot)bool{
 a:=strings.Split(c.scope()+"|exact-v2","|")
 b:=strings.Split(s.Scope,"|")
 if !c.doctorReady()||s.DoctorID!=c.DoctorID||s.LPU!=c.LPU||len(a)!=6||len(b)!=6{return false}
 for _,i:=range []int{0,1,2,4,5}{if a[i]!=b[i]{return false}}
 return true
}
