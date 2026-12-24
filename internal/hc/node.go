package hc

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/0cv/herdr-mobile-relay/internal/herdr"
)

// Bash creates an unexported default PATH when Core has none.
const nodeProbe = `case "$(declare -p PATH 2>/dev/null)" in 'declare -x PATH='*) ;; *) exit 0 ;; esac
if type -P node >/dev/null 2>&1; then exit 0; fi
unset HERDR_RELAY_ENV
HERDR_RELAY_BACKEND=herdr
. "$1" || exit 1
if dir=$(node_bin_dir '' 0); then printf '%s\0%s' "${PATH-}" "$dir"; fi`

func (c *Client) piEnvironment(call coreCall) (map[string]string, error) {
	if c.nodeLookupScript == "" {
		return nil, nil
	}
	failure := func() error {
		return errors.Join(herdr.ErrNotStarted, &herdr.CLIError{Code: "node_runtime_probe_failed"})
	}
	if !filepath.IsAbs(c.nodeLookupScript) {
		return nil, failure()
	}
	raw, err := call("machine.exec", map[string]any{
		"argv":    []string{"/bin/bash", "-c", nodeProbe, "herdr-node", c.nodeLookupScript},
		"env":     map[string]string{"BASH_ENV": ""},
		"timeout": 3,
	})
	if err != nil {
		return nil, failure()
	}
	var result struct {
		Stdout    *[]byte `json:"stdout"`
		Code      *int    `json:"code"`
		TimedOut  bool    `json:"timed_out"`
		Truncated bool    `json:"truncated"`
	}
	if json.Unmarshal(raw, &result) != nil || result.Stdout == nil || result.Code == nil || *result.Code != 0 || result.TimedOut || result.Truncated {
		return nil, failure()
	}
	if len(*result.Stdout) == 0 {
		return nil, nil
	}
	path, dir, ok := bytes.Cut(*result.Stdout, []byte{0})
	if !ok || !utf8.Valid(path) || !utf8.Valid(dir) || !filepath.IsAbs(string(dir)) || strings.ContainsRune(string(dir), os.PathListSeparator) || bytes.Contains(dir, []byte{0}) {
		return nil, failure()
	}
	segments := make([]string, 0, 2)
	for _, segment := range filepath.SplitList(string(path)) {
		if segment != "" {
			segments = append(segments, segment)
		}
	}
	segments = append(segments, string(dir))
	return map[string]string{"PATH": strings.Join(segments, string(os.PathListSeparator))}, nil
}
