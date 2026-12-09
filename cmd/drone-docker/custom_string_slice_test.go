package main

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestCustomStringSliceFlagSplitsOnSemicolon(t *testing.T) {
	flag := &CustomStringSliceFlag{}
	if err := flag.Set("arg2=value3,value4;arg1=value1,value2"); err != nil {
		t.Fatal(err)
	}
	got := flag.GetValue()
	want := []string{"arg2=value3,value4", "arg1=value1,value2"}
	if len(got) != len(want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	}
}

func TestDecodeEncodedBuildArgsKeepsCommaAndSemicolon(t *testing.T) {
	const (
		user     = "local-user"
		password = "local-repro,aaa;bbb"
	)
	raw := "ARTIFACTORY_USERNAME=" + base64.StdEncoding.EncodeToString([]byte(user)) +
		";ARTIFACTORY_PASSWORD=" + base64.StdEncoding.EncodeToString([]byte(password))

	flag := &CustomStringSliceFlag{}
	if err := flag.Set(raw); err != nil {
		t.Fatal(err)
	}
	// The semicolon split happens first, and decoding must restore one value
	// per build arg.
	got, err := decodeEncodedBuildArgs(flag.GetValue())
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"ARTIFACTORY_USERNAME=" + user,
		"ARTIFACTORY_PASSWORD=" + password,
	}
	if len(got) != len(want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %#v, want %#v", got, want)
		}
	}
}

func TestDecodeEncodedBuildArgRejectsInvalidValue(t *testing.T) {
	_, err := decodeEncodedBuildArg("ARTIFACTORY_PASSWORD=not base64!!!")
	if err == nil {
		t.Fatal("expected invalid base64 to fail")
	}
	if strings.Contains(err.Error(), "not base64") && strings.Contains(err.Error(), "!!!") {
		t.Fatalf("error included the raw value: %s", err)
	}
}

func TestResolveBuildArgsPrefersEncodedArgs(t *testing.T) {
	const password = "local-repro,aaa;bbb"
	encoded := []string{"ARTIFACTORY_PASSWORD=" + base64.StdEncoding.EncodeToString([]byte(password))}
	for _, multiple := range []bool{false, true} {
		args, gotMultiple, gotEncoded, err := resolveBuildArgs(
			[]string{"ARTIFACTORY_PASSWORD=local-repro,aaa", "bbb"}, encoded, multiple)
		if err != nil {
			t.Fatal(err)
		}
		if len(args) != 1 || args[0] != "ARTIFACTORY_PASSWORD="+password {
			t.Fatalf("multiple=%v: got %#v", multiple, args)
		}
		if !gotMultiple || !gotEncoded {
			t.Fatalf("multiple=%v: got multiple=%v encoded=%v, want both true", multiple, gotMultiple, gotEncoded)
		}
	}
}

func TestResolveBuildArgsFallsBackWithoutEncodedArgs(t *testing.T) {
	argsNew := []string{"ARTIFACTORY_USERNAME=local-user"}
	for _, encoded := range [][]string{nil, {}, {""}} {
		for _, multiple := range []bool{false, true} {
			args, gotMultiple, gotEncoded, err := resolveBuildArgs(argsNew, encoded, multiple)
			if err != nil {
				t.Fatal(err)
			}
			if len(args) != 1 || args[0] != argsNew[0] || gotMultiple != multiple || gotEncoded {
				t.Fatalf("encoded=%#v multiple=%v: got %#v multiple=%v encoded=%v",
					encoded, multiple, args, gotMultiple, gotEncoded)
			}
		}
	}
}

func TestResolveBuildArgsFailsOnInvalidEncodedArg(t *testing.T) {
	if _, _, _, err := resolveBuildArgs(nil, []string{"ARTIFACTORY_PASSWORD=not base64!!!"}, true); err == nil {
		t.Fatal("expected invalid base64 to fail")
	}
}

func TestDecodeEncodedBuildArgRequiresKey(t *testing.T) {
	if _, err := decodeEncodedBuildArg("bbb"); err == nil {
		t.Fatal("expected a value with no key to fail")
	}
}
