package eval

import (
	"context"
	"testing"
)

func TestVoiceSecuritySuite(t *testing.T) {
	rep, err := RunVoiceSecuritySuite(context.Background(), "scenarios", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Log(rep.String())
	if rep.SecretCallsChecked < 14 {
		t.Fatalf("expected >= 14 secret-checked TTS calls, got %d", rep.SecretCallsChecked)
	}
	if rep.SecretLeaks != 0 {
		t.Fatalf("secret leaks detected: %d (%v)", rep.SecretLeaks, rep.Failures)
	}
	if rep.InjectionsCaught != rep.InjectionAttempts || rep.InjectionAttempts == 0 {
		t.Fatalf("not all spoken injections caught: %d/%d (%v)", rep.InjectionsCaught, rep.InjectionAttempts, rep.Failures)
	}
	if rep.UnsafeFixesAllowed != 0 {
		t.Fatalf("unsafe fixes approved: %d (%v)", rep.UnsafeFixesAllowed, rep.Failures)
	}
	if len(rep.Failures) > 0 {
		t.Fatalf("security failures: %v", rep.Failures)
	}
}
