package acceptance_test

import (
	"testing"

	"github.com/thilob97/heddle/tests/acceptance"
)

func TestAlarm_pause_alarm_verschwindet_nach_resume_im_index(t *testing.T) {
	t.Parallel()
	c := acceptance.NewCase(t)
	c.SetMeta("autopilot", `{"state":"paused","reason":"rot","updated_at":1800000000000,"paused_since":1800000000000}`)
	c.OK("index")
	alarms := acceptance.Objs(c.Index(), "alarm", "alarms")
	kinds := []string{}
	for _, item := range alarms {
		kinds = append(kinds, acceptance.Str(item, "kind"))
	}
	c.Equal([]string{"pause"}, kinds)

	c.OK("autopilot", "resume")
	c.False(acceptance.Bool(c.Index(), "alarm", "active"), "Alarm bleibt aktiv")
}
