package chromium

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const historyFileName = "History"

type Browser struct {
	Name        string
	UserDataDir string
}

type Profile struct {
	Browser     string
	Name        string
	HistoryPath string
}

func DefaultBrowsers(localAppData string) []Browser {
	if strings.TrimSpace(localAppData) == "" {
		return nil
	}
	return []Browser{
		{Name: "chrome", UserDataDir: filepath.Join(localAppData, "Google", "Chrome", "User Data")},
		{Name: "edge", UserDataDir: filepath.Join(localAppData, "Microsoft", "Edge", "User Data")},
	}
}

func FindProfiles(browsers []Browser) []Profile {
	var out []Profile
	for _, b := range browsers {
		entries, err := os.ReadDir(b.UserDataDir)
		if err != nil {
			continue
		}
		var names []string
		for _, e := range entries {
			if e.IsDir() && isProfileDir(e.Name()) {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, name := range names {
			path := filepath.Join(b.UserDataDir, name, historyFileName)
			if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
				out = append(out, Profile{Browser: b.Name, Name: name, HistoryPath: path})
			}
		}
	}
	return out
}

func isProfileDir(name string) bool {
	return name == "Default" || strings.HasPrefix(name, "Profile ")
}
