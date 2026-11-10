package auth

import (
	"testing"
	"time"
)

func TestLoginLimiter(t *testing.T) {
	l := NewLoginLimiter(2, time.Minute)
	key := "ip|user"

	if !l.Allowed(key) {
		t.Fatal("primeira tentativa deveria passar")
	}
	l.Fail(key)
	if !l.Allowed(key) {
		t.Fatal("segunda tentativa deveria passar")
	}
	l.Fail(key)
	if l.Allowed(key) {
		t.Fatal("terceira tentativa deveria ser bloqueada")
	}
	l.Reset(key)
	if !l.Allowed(key) {
		t.Fatal("reset deveria liberar")
	}
}

func TestLoginLimiterWindow(t *testing.T) {
	l := NewLoginLimiter(1, 10*time.Millisecond)
	key := "ip|user"
	l.Fail(key)
	if l.Allowed(key) {
		t.Fatal("deveria bloquear dentro da janela")
	}
	time.Sleep(20 * time.Millisecond)
	if !l.Allowed(key) {
		t.Fatal("deveria liberar após a janela")
	}
}
