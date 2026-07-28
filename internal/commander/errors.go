package commander

import "errors"

var (
	ErrMissionNotFound    = errors.New("commander: mission not found")
	ErrTerminalRegression = errors.New("commander: status regression from terminal state")
)
