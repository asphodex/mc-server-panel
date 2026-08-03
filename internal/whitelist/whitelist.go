package whitelist

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"mc-server-panel/internal/models"
)

var nameRe = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)

// ValidName reports whether s is a plausible Minecraft username.
func ValidName(s string) bool { return nameRe.MatchString(s) }

var client = &http.Client{Timeout: 5 * time.Second}

// ResolveUUID looks up a player's Mojang UUID. It returns "" (without error)
// when the name is unknown or the API is unreachable — callers fall back to
// the derived offline UUID at write time.
func ResolveUUID(ctx context.Context, name string) string {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		"https://api.mojang.com/users/profiles/minecraft/"+url.PathEscape(name), nil)
	if err != nil {
		return ""
	}
	req.Header.Set("User-Agent", "mc-server-panel/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ""
	}
	var out struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(resp.Body).Decode(&out) != nil || len(out.ID) != 32 {
		return ""
	}
	var b [16]byte
	if _, err := hex.Decode(b[:], []byte(out.ID)); err != nil {
		return ""
	}
	return format(b)
}

// OfflineUUID derives the UUID an offline-mode server assigns to a player
// (UUIDv3 of "OfflinePlayer:<name>").
func OfflineUUID(name string) string {
	sum := md5.Sum([]byte("OfflinePlayer:" + name))
	sum[6] = (sum[6] & 0x0f) | 0x30
	sum[8] = (sum[8] & 0x3f) | 0x80
	return format(sum)
}

func format(b [16]byte) string {
	h := hex.EncodeToString(b[:])
	return h[0:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:32]
}

type fileEntry struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// WriteFile renders <dir>/whitelist.json. Online-mode servers get the resolved
// Mojang UUID when known; offline-mode servers always get the offline UUID,
// which is what they generate for joining players.
func WriteFile(dir string, entries []models.WhitelistEntry, onlineMode bool) error {
	out := make([]fileEntry, 0, len(entries))
	for _, e := range entries {
		id := OfflineUUID(e.Name)
		if onlineMode && e.UUID != "" {
			id = e.UUID
		}
		out = append(out, fileEntry{UUID: id, Name: e.Name})
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "whitelist.json"), append(b, '\n'), 0o644)
}
