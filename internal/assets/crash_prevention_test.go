package assets

import (
	"os"
	"strings"
	"testing"
)

// Both the embedded copy and the repository copy must keep the same OOM
// protection list: a drift would leave fail2ban or time sync killable.
func TestCrashPreventionProtectsSecurityServices(t *testing.T) {
	for _, path := range []string{"lib/crash-prevention.sh", "../../lib/crash-prevention.sh"} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		s := string(data)
		for _, svc := range []string{"fail2ban-server", "systemd-logind", "systemd-timesyncd", "caddy"} {
			if !strings.Contains(s, svc) {
				t.Errorf("%s: earlyoom avoid list missing %s", path, svc)
			}
		}
		if !strings.Contains(s, "Restart=on-failure") {
			t.Errorf("%s: fail2ban restart-on-failure drop-in missing", path)
		}
		if !strings.Contains(s, `caddy)$'"`) {
			t.Errorf("%s: earlyoom heredoc is truncated", path)
		}
		if strings.Count(s, "--- 3. Docker cleanup cron ---") != 1 {
			t.Errorf("%s: script tail was duplicated or lost", path)
		}
	}
}
