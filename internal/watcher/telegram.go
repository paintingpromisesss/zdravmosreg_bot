package watcher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type tgUpdate struct{
 ID int64 `json:"update_id"`
 Message *struct{
  Date int64 `json:"date"`
  Text string `json:"text"`
  Chat struct{ID int64 `json:"id"`; Type string `json:"type"`} `json:"chat"`
  From struct{ID int64 `json:"id"`; Bot bool `json:"is_bot"`} `json:"from"`
 } `json:"message"`
 Callback *tgCallback `json:"callback_query"`
}
func allowedUpdate(u tgUpdate,owner int64,now time.Time)bool{
 m:=u.Message
 return m!=nil && owner>0 && m.Chat.ID==owner && m.Chat.Type=="private" && m.From.ID==owner && !m.From.Bot && m.Date>=now.Unix()-120 && m.Date<=now.Unix()+60
}
func tgCall(ctx context.Context,client *http.Client,c config,method string,payload any,result any)error{
 body,e:=json.Marshal(payload);if e!=nil{return errors.New("cannot encode Telegram request")}
 req,e:=http.NewRequestWithContext(ctx,http.MethodPost,"https://api.telegram.org/bot"+c.Token+"/"+method,bytes.NewReader(body))
 if e!=nil{return errors.New("invalid Telegram configuration")}
 req.Header.Set("Content-Type","application/json")
 resp,e:=client.Do(req);if e!=nil{return errors.New("Telegram network request failed")}
 defer resp.Body.Close()
 var envelope struct{OK bool `json:"ok"`; Result json.RawMessage `json:"result"`; Description string `json:"description"`}
 if json.NewDecoder(io.LimitReader(resp.Body,2<<20)).Decode(&envelope)!=nil{return fmt.Errorf("Telegram %s invalid response (HTTP %d)",method,resp.StatusCode)}
 if resp.StatusCode!=200||!envelope.OK{
  if method=="editMessageText"&&resp.StatusCode==400{
   desc:=strings.ToLower(envelope.Description)
   if strings.Contains(desc,"message is not modified"){return nil}
   if strings.Contains(desc,"message to edit not found")||strings.Contains(desc,"message can't be edited")||strings.Contains(desc,"message cannot be edited"){return errScreenMissing}
  }
  return fmt.Errorf("Telegram %s failed (HTTP %d)",method,resp.StatusCode)
 }
 if result!=nil && json.Unmarshal(envelope.Result,result)!=nil{return errors.New("invalid Telegram result")}
 return nil
}
