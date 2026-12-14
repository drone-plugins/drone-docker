package main

import (
	"sort"
	"strconv"
	"strings"
)

// buildArgEnvPrefix is the prefix of the envs that each carry one build arg
// as KEY=value, numbered from 0: PLUGIN_BUILD_ARG_0, PLUGIN_BUILD_ARG_1, ...
const buildArgEnvPrefix = "PLUGIN_BUILD_ARG_"

// resolveBuildArgs returns the build args to use as ArgsNew and whether to use
// them. When build args are sent one per env they replace PLUGIN_BUILD_ARGS and
// PLUGIN_BUILD_ARGS_NEW, so values containing commas or semicolons are not split.
func resolveBuildArgs(argsNew []string, isMultipleBuildArgs bool, environ []string) ([]string, bool) {
	if perEnv := buildArgsPerEnv(environ); len(perEnv) > 0 {
		return perEnv, true
	}
	return argsNew, isMultipleBuildArgs
}

// buildArgsPerEnv returns the build args found in environ (formatted like
// os.Environ) under PLUGIN_BUILD_ARG_<n>, ordered by n. Each value is
// returned unchanged, so commas, semicolons and '=' inside it are kept.
func buildArgsPerEnv(environ []string) []string {
	type indexedArg struct {
		index int
		arg   string
	}
	var found []indexedArg
	for _, env := range environ {
		name, value, ok := strings.Cut(env, "=")
		if !ok || value == "" || !strings.HasPrefix(name, buildArgEnvPrefix) {
			continue
		}
		index, ok := parseBuildArgIndex(strings.TrimPrefix(name, buildArgEnvPrefix))
		if !ok {
			continue
		}
		found = append(found, indexedArg{index: index, arg: value})
	}
	sort.Slice(found, func(i, j int) bool { return found[i].index < found[j].index })

	args := make([]string, 0, len(found))
	for _, f := range found {
		args = append(args, f.arg)
	}
	return args
}

// parseBuildArgIndex accepts only plain digits, so names such as
// PLUGIN_BUILD_ARG_FOO or PLUGIN_BUILD_ARG_+1 are not read as build args.
func parseBuildArgIndex(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	index, err := strconv.Atoi(s)
	if err != nil {
		return 0, false
	}
	return index, true
}
