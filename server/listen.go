package main

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

var identityAuthModes = []string{"access", "jwt"}

func verifiesIdentity(authMode string) bool {
	for _, m := range identityAuthModes {
		if m == authMode {
			return true
		}
	}
	return false
}

func isLoopbackAddr(addr string) bool {
	return strings.HasPrefix(addr, "127.0.0.1:") || strings.HasPrefix(addr, "localhost:") || strings.HasPrefix(addr, "[::1]:")
}

func checkListen(listen, adminListen, authMode string, listenAny bool) error {
	if listenAny && !verifiesIdentity(authMode) {
		return fmt.Errorf("--listen-any só vale com autenticação que verifica identidade (%s); com --auth %s o bind fica restrito ao loopback", strings.Join(identityAuthModes, ", "), authMode)
	}
	addrs := []struct{ flag, addr string }{{"--listen", listen}, {"--admin-listen", adminListen}}
	for i, a := range addrs {
		if i == 1 && a.addr == "" {
			continue
		}
		if isLoopbackAddr(a.addr) {
			continue
		}
		if !listenAny {
			return fmt.Errorf("%s precisa ser loopback (127.0.0.1, localhost ou [::1]); para ouvir fora do loopback use --listen-any com --auth %s", a.flag, strings.Join(identityAuthModes, "|"))
		}
		_, port, err := net.SplitHostPort(a.addr)
		if err != nil {
			return fmt.Errorf("%s inválido: %v", a.flag, err)
		}
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("%s inválido: porta %q", a.flag, port)
		}
	}
	return nil
}
