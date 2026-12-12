package mqttService

import (
	"fmt"
	"strings"
	"testing"
)

func TestMqttConfigStringRedactsPassword(t *testing.T) {
	cfg := MqttConfig{Server: "broker", Port: 1883, Username: "someuser", Password: "s3cret"}
	for _, format := range []string{"%v", "%+v", "%s"} {
		out := fmt.Sprintf(format, cfg)
		if strings.Contains(out, "s3cret") {
			t.Errorf("%s leaked the password: %s", format, out)
		}
		if !strings.Contains(out, "broker") || !strings.Contains(out, "someuser") {
			t.Errorf("%s should still show non-secret fields: %s", format, out)
		}
	}
}
