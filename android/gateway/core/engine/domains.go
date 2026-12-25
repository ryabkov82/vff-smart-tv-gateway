package engine

import (
	_ "embed"
	"encoding/json"
)

// youtube.json is copied from profiles/youtube.json by the Android build script
// so the gateway reuses the Windows domain policy.
//
//go:embed youtube.json
var youtubeJSON []byte

func YouTubeDomains() []string {
	var profile struct {
		Domains []string `json:"domains"`
	}
	if err := json.Unmarshal(youtubeJSON, &profile); err != nil || len(profile.Domains) == 0 {
		return []string{"youtube.com", "youtu.be", "googlevideo.com", "ytimg.com", "ggpht.com", "youtubei.googleapis.com"}
	}
	return append([]string(nil), profile.Domains...)
}
