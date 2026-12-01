package main

import (
	"encoding/base64"
	"fmt"
	"strings"
)

// CustomStringSliceFlag is like a regular StringSlice flag but with
// semicolon as a delimiter
type CustomStringSliceFlag struct {
	Value []string
}

func (f *CustomStringSliceFlag) GetValue() []string {
	if f.Value == nil {
		return make([]string, 0)
	}
	return f.Value
}

func (f *CustomStringSliceFlag) String() string {
	if f.Value == nil {
		return ""
	}
	return strings.Join(f.Value, ";")
}

func (f *CustomStringSliceFlag) Set(v string) error {
	for _, s := range strings.Split(v, ";") {
		s = strings.TrimSpace(s)
		f.Value = append(f.Value, s)
	}
	return nil
}

// decodeEncodedBuildArgs base64-decodes each KEY=VALUE entry. The value is the
// encoded part, so a secret may contain ',' or ';' without being split. The
// key and the first '=' stay literal; padding '=' stays inside the value.
func decodeEncodedBuildArgs(args []string) ([]string, error) {
	decoded := make([]string, 0, len(args))
	for _, entry := range args {
		if strings.TrimSpace(entry) == "" {
			continue
		}
		item, err := decodeEncodedBuildArg(entry)
		if err != nil {
			return nil, err
		}
		decoded = append(decoded, item)
	}
	return decoded, nil
}

func decodeEncodedBuildArg(entry string) (string, error) {
	eq := strings.IndexByte(entry, '=')
	if eq <= 0 {
		return "", fmt.Errorf("encoded build arg is missing key=value")
	}
	key := entry[:eq]
	raw, err := base64.StdEncoding.DecodeString(entry[eq+1:])
	if err != nil {
		return "", fmt.Errorf("encoded build arg %s is not valid base64", key)
	}
	return key + "=" + string(raw), nil
}
