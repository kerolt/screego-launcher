package core

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Written on first run; afterwards the file belongs to the user and can be
// edited freely with an external editor. LAN mode only: HTTP, no TLS.
const configTemplate = `# Screego server configuration (managed by Screego Launcher)
# Docs: https://screego.net/#/config
#
# LAN mode: plain HTTP, no TLS certificates required.
# Every device on the network must open the URL shown in the launcher,
# otherwise screen sharing will not work.

# External IP announced to clients. The launcher rewrites this line on start
# based on the network interface you selected.
SCREEGO_EXTERNAL_IP={{EXTERNAL_IP}}

# Secret used for cookie authentication (auto-generated, keep private).
SCREEGO_SECRET={{SECRET}}

# LAN mode -> no TLS.
SCREEGO_SERVER_TLS=false
SCREEGO_TLS_CERT_FILE=
SCREEGO_TLS_KEY_FILE=

# HTTP server listen address.
SCREEGO_SERVER_ADDRESS=0.0.0.0:5050

# TURN server listen address.
SCREEGO_TURN_ADDRESS=0.0.0.0:3478

# Login is not required inside a trusted LAN.
SCREEGO_AUTH_MODE=none

# Log level: debug, info, warn, error
SCREEGO_LOG_LEVEL=info
`

const (
	secretPlaceholder = "__UNCHANGED__"
	maxConfigBytes    = 64 * 1024
)

var (
	secretLineRe     = regexp.MustCompile(`(?m)^([ \t]*SCREEGO_SECRET[ \t]*=[ \t]*)([^\r\n]*?)[ \t]*\r?$`)
	configLineRe     = regexp.MustCompile(`^[ \t]*(SCREEGO_[A-Z0-9_]+)[ \t]*=[ \t]*(.*?)[ \t]*$`)
	keyValueRe       = regexp.MustCompile(`^SCREEGO_[A-Z0-9_]+[ \t]*=.*$`)
	externalIPLineRe = regexp.MustCompile(`(?m)^[ \t]*SCREEGO_EXTERNAL_IP=.*\r?$`)
)

type ConfigValidationError struct {
	Message string
}

func (e *ConfigValidationError) Error() string {
	return e.Message
}

func randomSecret() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// ListInterfaces returns IPv4 interfaces usable as the LAN address; en0
// (macOS Wi-Fi) first. Mirrors os.networkInterfaces() semantics: the first
// non-internal IPv4 address per interface.
func ListInterfaces() []NicInfo {
	result := []NicInfo{}
	ifaces, err := net.Interfaces()
	if err != nil {
		return result
	}
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, addr := range addrs {
			ipnet, ok := addr.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipnet.IP.To4()
			if ip4 == nil || ip4.IsLoopback() {
				continue
			}
			mac := iface.HardwareAddr.String()
			result = append(result, NicInfo{
				ID:          iface.Name,
				Name:        iface.Name,
				Address:     ip4.String(),
				Netmask:     ipv4MaskString(ipnet.Mask),
				MAC:         strings.ToLower(mac),
				Recommended: iface.Name == "en0",
			})
			break // first IPv4 address per interface
		}
	}
	sort.SliceStable(result, func(i, j int) bool {
		if result[i].Recommended != result[j].Recommended {
			return result[i].Recommended
		}
		return result[i].Name < result[j].Name
	})
	return result
}

func ipv4MaskString(mask net.IPMask) string {
	if len(mask) != net.IPv4len {
		return ""
	}
	return fmt.Sprintf("%d.%d.%d.%d", mask[0], mask[1], mask[2], mask[3])
}

func EnsureConfigFile(file string, externalIP string) error {
	if _, err := os.Stat(file); err == nil {
		return nil
	}
	secret, err := randomSecret()
	if err != nil {
		return err
	}
	content := strings.Replace(configTemplate, "{{EXTERNAL_IP}}", externalIP, 1)
	content = strings.Replace(content, "{{SECRET}}", secret, 1)
	return os.WriteFile(file, []byte(content), 0o600)
}

func readConfig(file string) string {
	raw, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	return string(raw)
}

// ReadConfigRedacted returns config text with the SCREEGO_SECRET value
// replaced by the placeholder, so the secret never crosses the binding
// boundary.
func ReadConfigRedacted(file string) string {
	content := readConfig(file)
	loc := secretLineRe.FindStringSubmatchIndex(content)
	if loc == nil {
		return content
	}
	return content[:loc[0]] + content[loc[2]:loc[3]] + secretPlaceholder + content[loc[1]:]
}

// ValidateConfigContent checks that every non-blank, non-comment line is a
// `SCREEGO_*=value` pair, matching the renderer's editor rules.
func ValidateConfigContent(content string) error {
	if len(content) > maxConfigBytes {
		return &ConfigValidationError{Message: "配置内容过大（上限 64KB）"}
	}
	if strings.TrimSpace(content) == "" {
		return &ConfigValidationError{Message: "配置内容不能为空"}
	}
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !keyValueRe.MatchString(trimmed) {
			return &ConfigValidationError{
				Message: fmt.Sprintf("第 %d 行无效：只允许 SCREEGO_* 键（注释请以 # 开头）", i+1),
			}
		}
	}
	return nil
}

// WriteConfig persists edited config. Comments survive untouched; when the
// SECRET line still carries the redaction placeholder the current on-disk
// secret is restored, so a round-trip never leaks or loses it.
func WriteConfig(file string, content string) error {
	if err := ValidateConfigContent(content); err != nil {
		return err
	}
	currentSecret := ParseConfig(file)["SCREEGO_SECRET"]
	next := content
	if currentSecret != "" {
		if loc := secretLineRe.FindStringSubmatchIndex(next); loc != nil {
			value := strings.TrimSpace(next[loc[4]:loc[5]])
			if value == secretPlaceholder {
				next = next[:loc[0]] + next[loc[2]:loc[3]] + currentSecret + next[loc[1]:]
			}
		}
	}
	if !strings.HasSuffix(next, "\n") {
		next += "\n"
	}
	return os.WriteFile(file, []byte(next), 0o600)
}

func ParseConfig(file string) map[string]string {
	values := map[string]string{}
	for _, line := range strings.Split(readConfig(file), "\n") {
		m := configLineRe.FindStringSubmatch(strings.TrimSuffix(line, "\r"))
		if m != nil {
			values[m[1]] = m[2]
		}
	}
	return values
}

// SetExternalIP rewrites SCREEGO_EXTERNAL_IP in place, keeping comments and
// other keys. Returns whether the file changed.
func SetExternalIP(file string, ip string) (bool, error) {
	content := readConfig(file)
	replacement := "SCREEGO_EXTERNAL_IP=" + ip
	if loc := externalIPLineRe.FindStringIndex(content); loc != nil {
		next := content[:loc[0]] + replacement + content[loc[1]:]
		if next == content {
			return false, nil
		}
		return true, os.WriteFile(file, []byte(next), 0o600)
	}
	next := strings.TrimRight(content, " \t\r\n") + "\n" + replacement + "\n"
	return true, os.WriteFile(file, []byte(next), 0o600)
}

func ParsePort(address string, fallback int) int {
	idx := strings.LastIndex(address, ":")
	if idx == -1 {
		return fallback
	}
	port, err := strconv.Atoi(address[idx+1:])
	if err != nil || port <= 0 || port >= 65536 {
		return fallback
	}
	return port
}
