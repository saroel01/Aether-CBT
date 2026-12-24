package sysops

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"strconv"
)

// adminTaskFlag starts this program as a short task with administrator rights, instead of
// reopening the whole panel: the exam server keeps running and only this one change is allowed.
const adminTaskFlag = "--aether-admin-task"

type adminTask struct {
	Kind   string         `json:"kind"` // "allow", "revoke", "static", "dhcp"
	Port   int            `json:"port,omitempty"`
	Static StaticIPConfig `json:"static,omitzero"`
}

func (t adminTask) args() (string, error) {
	raw, err := json.Marshal(t)
	if err != nil {
		return "", err
	}
	return adminTaskFlag + " " + base64.RawURLEncoding.EncodeToString(raw), nil
}

func parseAdminTask(args []string) (adminTask, bool, error) {
	var task adminTask
	if len(args) == 0 || args[0] != adminTaskFlag {
		return task, false, nil
	}
	if len(args) != 2 {
		return task, true, errors.New("admin task without content")
	}
	raw, err := base64.RawURLEncoding.DecodeString(args[1])
	if err != nil {
		return task, true, err
	}
	if err := json.Unmarshal(raw, &task); err != nil {
		return task, true, err
	}
	// The process has administrator rights, so everything is checked again here.
	switch task.Kind {
	case "allow", "revoke":
		err = ValidatePort(task.Port)
	case "static":
		err = ValidateStaticIPConfig(task.Static)
	case "dhcp":
		err = ValidateInterfaceName(task.Static.InterfaceName)
	default:
		err = errors.New("unknown admin task " + strconv.Quote(task.Kind))
	}
	return task, true, err
}
