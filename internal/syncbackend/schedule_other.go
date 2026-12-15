//go:build !darwin

package syncbackend

import (
	"errors"

	"squirrel-manager/internal/rime"
)

func ApplyLaunchAgent(_ rime.Paths, _ ScheduleConfig) error {
	return errors.New("当前平台暂不支持系统定时任务")
}
