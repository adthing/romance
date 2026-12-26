package scrape

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"

	"romance/internal/store"
)

// hasheous recognises ROMs by content. It has no artwork of its own: it tells
// the sources asked after it exactly which game to look up.
type hasheous struct {
	api string
	c   *client
}

func newHasheous() *hasheous {
	return &hasheous{api: "https://hasheous.org/api/v1/", c: newClient(time.Second)}
}

func (h *hasheous) ID() string    { return "hasheous" }
func (h *hasheous) Name() string  { return "Hasheous" }
func (h *hasheous) Ready() string { return "" }

// hasheousIDs maps Hasheous's names for other sources to ours.
var hasheousIDs = map[string]string{"IGDB": "igdb", "LaunchBox": "launchbox", "SteamGridDb": "steamgriddb"}

func (h *hasheous) Search(ctx context.Context, q Query) (Result, error) {
	var r Result
	if q.Text != "" { // it only knows files, not names
		return r, nil
	}
	hash, size, err := q.contentHash()
	if err != nil || hash == nil {
		return r, err
	}
	// Every hash sent has to match, and its lists don't all have each kind, so
	// send only one.
	body, _ := json.Marshal(hash)
	var b []byte
	for attempt := 0; ; attempt++ {
		req, err := http.NewRequest("POST", h.api+"Lookup/ByHash?returnFields=Signatures,Metadata", strings.NewReader(string(body)))
		if err != nil {
			return r, err
		}
		req.Header.Set("Content-Type", "application/json")
		var code int
		if code, b, err = h.c.do(ctx, req, 8<<20); err != nil {
			return r, err
		}
		if code == http.StatusOK {
			break
		}
		switch {
		case code == http.StatusNotFound:
			return r, nil
		case code == http.StatusTooManyRequests && attempt < 3:
			select {
			case <-ctx.Done():
				return r, ctx.Err()
			case <-time.After(time.Duration(attempt+1) * 5 * h.c.gap):
			}
		case code == http.StatusTooManyRequests:
			return r, stopf("Hasheous is limiting requests. Try again later")
		case code == http.StatusUnauthorized || code == http.StatusForbidden:
			return r, stopf("Hasheous refused access")
		default:
			return r, fmt.Errorf("Hasheous answered with error %d", code)
		}
	}
	var a struct {
		Name      string `json:"name"`
		Signature struct {
			ROM struct {
				Size text `json:"size"`
			} `json:"rom"`
		} `json:"signature"`
		Metadata []struct {
			Source string `json:"source"`
			ID     text   `json:"id"`
		} `json:"metadata"`
	}
	if err := decode(b, &a, "Hasheous"); err != nil {
		return r, err
	}
	// Unrelated files can share a CRC, but hardly ever a size as well.
	if s, _ := strconv.ParseInt(string(a.Signature.ROM.Size), 10, 64); hash["crc"] != "" && s != size {
		return r, nil
	}
	if a.Name == "" {
		return r, nil
	}
	r.Identity = &store.Identity{Name: a.Name, IDs: map[string]int{}}
	for _, m := range a.Metadata {
		id, err := strconv.Atoi(string(m.ID))
		if ours := hasheousIDs[m.Source]; ours != "" && err == nil && id > 0 {
			r.Identity.IDs[ours] = id
		}
	}
	return r, nil
}

func (h *hasheous) Image(context.Context, store.Candidate) ([]byte, error) {
	return nil, errors.New("Hasheous has no images")
}

// contentHash returns one hash of the ROM itself and the ROM's size, or nil if
// there is nothing useful to hash. For a zip that is the ROM inside, whose CRC
// the zip already lists.
func (q Query) contentHash() (map[string]string, int64, error) {
	f := q.Game.LaunchFile()
	switch strings.ToLower(path.Ext(f.Path)) {
	case ".cue", ".m3u", ".chd", ".7z":
		return nil, 0, nil
	case ".zip":
		z, err := zip.OpenReader(q.File)
		if err != nil {
			return nil, 0, errors.New("can't read the ROM")
		}
		defer z.Close()
		if len(z.File) != 1 || z.File[0].CRC32 == 0 {
			return nil, 0, nil
		}
		return map[string]string{"crc": fmt.Sprintf("%08x", z.File[0].CRC32)}, int64(z.File[0].UncompressedSize64), nil
	}
	if f.Size > hashLimit {
		return nil, 0, nil
	}
	h, err := q.Hashes()
	return map[string]string{"sha1": h.SHA1}, f.Size, err
}
