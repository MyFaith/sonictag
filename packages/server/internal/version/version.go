package version

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const FallbackVersion = "2.0.3"

// BuildVersion 可在编译时通过 -ldflags "-X .../version.BuildVersion=x.y.z" 注入。
var BuildVersion string

var (
	once          sync.Once
	cachedVersion string
)

func GetCurrentVersion() string {
	once.Do(func() {
		if trimmed := strings.TrimSpace(BuildVersion); trimmed != "" {
			cachedVersion = strings.TrimPrefix(trimmed, "v")
			return
		}
		if dir, err := os.Getwd(); err == nil {
			for i := 0; i < 6; i++ {
				pkgPath := filepath.Join(dir, "package.json")
				if raw, err := os.ReadFile(pkgPath); err == nil {
					var val struct {
						Name    string `json:"name"`
						Version string `json:"version"`
					}
					if json.Unmarshal(raw, &val) == nil && val.Name == "sonictag" {
						if trimmed := strings.TrimSpace(val.Version); trimmed != "" {
							cachedVersion = trimmed
							return
						}
					}
				}
				parent := filepath.Dir(dir)
				if parent == dir {
					break
				}
				dir = parent
			}
		}
		cachedVersion = FallbackVersion
	})
	return cachedVersion
}
