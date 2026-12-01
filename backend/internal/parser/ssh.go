package parser

import (
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Double-Cloth/NetSentinel/engine/event"
)

var sshHeader = regexp.MustCompile(`^(\S+) sshd(?:\[[0-9]+\])?: (.*)$`)
var sshAuth = regexp.MustCompile(`^(Failed|Accepted) (password|publickey|keyboard-interactive(?:/pam)?) for (invalid user )?(\S+) from (\S+) port ([0-9]+)(?: ssh2)?(?:[: ].*)?$`)

func parseSSH(text string, cfg Config, location *time.Location) (event.Event, string) {
	var e event.Event
	var timestamp time.Time
	var err error
	var header string
	if cfg.Format == "ssh_rfc3339" {
		stamp, tail, ok := strings.Cut(text, " ")
		if !ok {
			return e, "FORMAT_INVALID"
		}
		timestamp, err = time.Parse(time.RFC3339Nano, stamp)
		header = tail
	} else {
		if len(text) < 16 || text[15] != ' ' {
			return e, "FORMAT_INVALID"
		}
		stamp := fmt.Sprintf("%04d %s", cfg.Year, text[:15])
		timestamp, err = time.ParseInLocation("2006 Jan _2 15:04:05", stamp, location)
		// 拒绝 DST 跳跃造成的隐式归一化，不猜测不存在的本地时间。
		if err == nil && timestamp.Format("2006 Jan _2 15:04:05") != stamp {
			return e, "TIME_INVALID"
		}
		if err == nil {
			_, offset := timestamp.Zone()
			for _, delta := range []time.Duration{-24 * time.Hour, 24 * time.Hour} {
				_, otherOffset := timestamp.Add(delta).Zone()
				other := timestamp.Add(time.Duration(offset-otherOffset) * time.Second)
				if offset != otherOffset && other.Format("2006 Jan _2 15:04:05") == stamp {
					return e, "TIME_AMBIGUOUS"
				}
			}
		}
		header = text[16:]
	}
	if err != nil {
		return e, "TIME_INVALID"
	}
	parts := sshHeader.FindStringSubmatch(header)
	if parts == nil {
		return e, "FORMAT_INVALID"
	}
	if parts[1] != cfg.SourceHost {
		return e, "HOST_MISMATCH"
	}
	message := parts[2]
	if message != "Failed" && message != "Accepted" && !strings.HasPrefix(message, "Failed ") && !strings.HasPrefix(message, "Accepted ") {
		return e, "IGNORED"
	}
	auth := sshAuth.FindStringSubmatch(message)
	if auth == nil {
		return e, "AUTH_INVALID"
	}
	ip, code := normalizeIP(auth[5])
	if code != "" {
		return e, code
	}
	port, err := strconv.Atoi(auth[6])
	if err != nil || port < 1 || port > 65535 {
		return e, "AUTH_INVALID"
	}
	invalid := auth[3] != ""
	if invalid && auth[1] == "Accepted" {
		return e, "AUTH_INVALID"
	}
	e = event.Event{TimeUS: timestamp.UnixMicro(), Source: "ssh", SourceHost: cfg.SourceHost, Kind: "ssh.auth_failed", SrcIP: ip,
		User: &event.User{Name: auth[4]}, SSH: &event.SSH{InvalidUser: &invalid, AuthMethod: auth[2]}}
	if auth[1] == "Accepted" {
		e.Kind = "ssh.auth_success"
	}
	return e, ""
}

func normalizeIP(value string) (string, string) {
	ip, err := netip.ParseAddr(value)
	if err != nil || ip.Zone() != "" {
		return "", "IP_INVALID"
	}
	return ip.Unmap().String(), ""
}
