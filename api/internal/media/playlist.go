package media

import (
	"fmt"
	"math"
	"strings"
)

// SubtitleTrack is one subtitle language in the master playlist.
type SubtitleTrack struct {
	Lang     string // "bn" or "en"
	Name     string // "Bangla (auto-generated)"
	Playlist string // URI relative to the master playlist
	Default  bool
}

// TrackName is the contract label for a subtitle language.
func TrackName(lang string) string {
	switch lang {
	case "en":
		return "English (auto-translated)"
	default:
		return "Bangla (auto-generated)"
	}
}

// MasterPlaylist writes an HLS master playlist with one #EXT-X-MEDIA per subtitle language.
func MasterPlaylist(variants []Variant, subs []SubtitleTrack, variantPrefix string) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:7\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	for _, s := range subs {
		def := "NO"
		if s.Default {
			def = "YES"
		}
		fmt.Fprintf(&b, "#EXT-X-MEDIA:TYPE=SUBTITLES,GROUP-ID=\"subs\",NAME=%q,LANGUAGE=%q,DEFAULT=%s,AUTOSELECT=YES,URI=%q\n",
			s.Name, s.Lang, def, s.Playlist)
	}
	for _, v := range variants {
		fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=%d,RESOLUTION=%dx%d", v.Bandwidth, v.Width, v.Height)
		if len(subs) > 0 {
			b.WriteString(",SUBTITLES=\"subs\"")
		}
		fmt.Fprintf(&b, "\n%s%s\n", variantPrefix, v.Playlist)
	}
	return b.String()
}

// SubtitlePlaylist is a one-segment media playlist that points at a whole WebVTT file.
func SubtitlePlaylist(vttURI string, duration float64) string {
	d := math.Max(duration, 1)
	return fmt.Sprintf("#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n"+
		"#EXT-X-PLAYLIST-TYPE:VOD\n#EXTINF:%.3f,\n%s\n#EXT-X-ENDLIST\n", int(math.Ceil(d)), d, vttURI)
}
