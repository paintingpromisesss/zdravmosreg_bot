package watcher

import "time"

// One private owner: one pending text-input state, serialized by handler.mu.
// The menu ID itself is durable in menuState.PanelID.
type inputState struct{mode string;until time.Time}
func (s *inputState) begin(mode string){s.mode=mode;s.until=time.Now().Add(5*time.Minute)}
func (s *inputState) clear(){*s=inputState{}}
func (s inputState) active(now time.Time)bool{return s.mode!=""&&now.Before(s.until)}
