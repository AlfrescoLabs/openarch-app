package setup

import (
	"strings"
	"testing"

	"github.com/AlfrescoLabs/openarch-app/internal/stack"
)

func TestOpenArchPort(t *testing.T) {
	def := Config{Sources: stack.Sources{Alfresco: 1}}
	if got := string(renderOverride(def)); !strings.Contains(got, `"${BIND_IP:-127.0.0.1}:8090:8080"`) {
		t.Fatalf("default override has no port 8090:\n%s", got)
	}
	c := def
	c.OpenArchPort = 8091
	if got := string(renderOverride(c)); !strings.Contains(got, `"${BIND_IP:-127.0.0.1}:8091:8080"`) || strings.Contains(got, ":8090:") {
		t.Fatalf("override does not publish 8091 only:\n%s", got)
	}
	if c.HostOpenArchPort() != 8091 || def.HostOpenArchPort() != stack.OpenArchPort {
		t.Fatal("HostOpenArchPort")
	}
	for _, p := range []int{0, 8090, 8091} {
		if err := checkOpenArchPort(Config{OpenArchPort: p}); err != nil {
			t.Errorf("port %d: %v", p, err)
		}
	}
	for _, p := range []int{-1, 70000, 80, 9096, 9103, 8081} {
		if err := checkOpenArchPort(Config{OpenArchPort: p}); err == nil {
			t.Errorf("port %d: no error", p)
		}
	}
}
