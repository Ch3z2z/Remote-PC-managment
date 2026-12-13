package patches

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"path"
	"regexp"
	"strings"
)

var (
	patchID     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	packageFile = regexp.MustCompile(`(?i)^[a-z0-9][a-z0-9._-]{0,99}\.exe$`)
)

func ValidID(id string) bool { return patchID.MatchString(id) }

// Windows reserves device names even when they have an extension.
func validLocalPackageFile(name string) bool {
	if !packageFile.MatchString(name) {
		return false
	}
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return false
	}
	if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9' {
		return false
	}
	return true
}

type Package struct {
	URL    string   `json:"url,omitempty"`
	File   string   `json:"file,omitempty"`
	SHA256 string   `json:"sha256"`
	Args   []string `json:"args,omitempty"`
}

func readPackage(reader io.Reader, id string) (Package, error) {
	if !ValidID(id) {
		return Package{}, errors.New("invalid patch ID")
	}
	const limit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(reader, limit+1))
	if err != nil {
		return Package{}, err
	}
	if len(data) > limit {
		return Package{}, errors.New("patch catalog is larger than 64 KiB")
	}
	var catalog map[string]Package
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&catalog) != nil || decoder.Decode(new(any)) != io.EOF {
		return Package{}, errors.New("invalid patch catalog")
	}
	pkg, ok := catalog[id]
	if !ok {
		return Package{}, errors.New("patch is not approved in the local catalog")
	}
	if (pkg.URL == "") == (pkg.File == "") {
		return Package{}, errors.New("catalog entry must contain either an HTTPS URL or a local package filename")
	}
	if pkg.URL != "" {
		source, err := url.Parse(pkg.URL)
		if err != nil || source.Scheme != "https" || source.Hostname() == "" || source.User != nil || source.Fragment != "" || !strings.EqualFold(path.Ext(source.Path), ".exe") {
			return Package{}, errors.New("catalog URL must be a direct HTTPS URL to an .exe")
		}
	} else if !validLocalPackageFile(pkg.File) {
		return Package{}, errors.New("catalog file must be a plain .exe filename in the local Packages folder")
	}
	digest, err := hex.DecodeString(pkg.SHA256)
	if err != nil || len(digest) != 32 {
		return Package{}, errors.New("catalog entry needs a SHA-256 digest")
	}
	if len(pkg.Args) > 20 {
		return Package{}, errors.New("catalog entry has too many installer arguments")
	}
	for _, arg := range pkg.Args {
		if len(arg) > 256 || strings.ContainsAny(arg, "\x00\r\n") {
			return Package{}, errors.New("invalid local installer argument")
		}
	}
	pkg.SHA256 = strings.ToLower(pkg.SHA256)
	return pkg, nil
}
