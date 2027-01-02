package cli

import (
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/135yshr/whisker/pkg/dialect"
)

// testArgs are what the command line of test says.
type testArgs struct {
	files        []string
	fuzz         bool
	fuzzTime     string
	mutate       bool
	cover        bool
	coverProfile string
	// seed and count are nil where -seed and -prop-count were not given.
	seed  *uint64
	count *int
}

// flagValue reads the value of the flag name at args[*i], written as
// "name value" or "name=value", and moves *i past it. It answers false when
// args[*i] is another argument.
func flagValue(args []string, i *int, name string) (value string, found bool, err error) {
	a := args[*i]
	if v, ok := strings.CutPrefix(a, name+"="); ok {
		return v, true, nil
	}
	if a != name {
		return "", false, nil
	}
	if *i+1 >= len(args) {
		return "", false, fmt.Errorf("error: %s needs a value", name)
	}
	*i++
	return args[*i], true, nil
}

// parseTestArgs reads the command line of test. A flag it does not know is an
// error: one that was dropped would leave a run that looks like the run asked
// for.
func parseTestArgs(args []string) (testArgs, error) {
	out := testArgs{}
	var seed, count *string
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "-fuzz":
			out.fuzz = true
			continue
		case "-mutate":
			out.mutate = true
			continue
		case "-cover":
			out.cover = true
			continue
		}
		if v, ok, err := flagValue(args, &i, "-seed"); err != nil {
			return out, err
		} else if ok {
			seed = &v
			continue
		}
		if v, ok, err := flagValue(args, &i, "-prop-count"); err != nil {
			return out, err
		} else if ok {
			count = &v
			continue
		}
		if v, ok, err := flagValue(args, &i, "-fuzztime"); err != nil {
			return out, err
		} else if ok {
			if v == "" {
				return out, errors.New("error: -fuzztime needs a value")
			}
			out.fuzzTime = v
			continue
		}
		if v, ok, err := flagValue(args, &i, "-coverprofile"); err != nil {
			return out, err
		} else if ok {
			if v == "" {
				return out, errors.New("error: -coverprofile needs a value")
			}
			out.coverProfile, out.cover = v, true
			continue
		}
		if strings.HasPrefix(args[i], "-") {
			return out, fmt.Errorf("error: Unknown flag for test: %s", args[i])
		}
		out.files = append(out.files, args[i])
	}

	if count != nil {
		n, err := strconv.Atoi(*count)
		if err != nil || n < 1 {
			return out, fmt.Errorf("error: -prop-count must be 1 or more, got %q", *count)
		}
		out.count = &n
	}
	if seed != nil {
		n, err := strconv.ParseUint(*seed, 10, 64)
		if err != nil {
			return out, fmt.Errorf("error: -seed must be a non-negative whole number, got %q", *seed)
		}
		out.seed = &n
	}
	return out, nil
}

// parseBuildArgs reads the command line of build: one file, and the name -o
// gives the binary, in either order.
func parseBuildArgs(args []string) (file, output string, err error) {
	for i := 0; i < len(args); i++ {
		if v, ok, err := flagValue(args, &i, "-o"); err != nil {
			return "", "", err
		} else if ok {
			if v == "" {
				return "", "", errors.New("error: -o needs a value")
			}
			output = v
			continue
		}
		switch {
		case args[i] == "":
			return "", "", errors.New("error: build was given an empty file name")
		case strings.HasPrefix(args[i], "-"):
			return "", "", fmt.Errorf("error: Unknown flag for build: %s", args[i])
		case file != "":
			return "", "", errors.New("error: build takes one file")
		}
		file = args[i]
	}
	if file == "" {
		return "", "", fmt.Errorf("error: Please specify a %s file", dialect.Whisker.Ext)
	}
	return file, output, nil
}

// parseFileArg reads the command line of a command that takes one file and no
// flags.
func parseFileArg(command string, args []string) (string, error) {
	file := ""
	for _, a := range args {
		switch {
		case a == "":
			return "", fmt.Errorf("error: %s was given an empty file name", command)
		case strings.HasPrefix(a, "-"):
			return "", fmt.Errorf("error: Unknown flag for %s: %s", command, a)
		case file != "":
			return "", fmt.Errorf("error: %s takes one file", command)
		}
		file = a
	}
	if file == "" {
		return "", fmt.Errorf("error: Please specify a %s file", dialect.Whisker.Ext)
	}
	return file, nil
}

// helpTopic reads the command line of help: the command to show, or "" for the
// usage. The second word of export lean, export go and lean path is taken too.
func helpTopic(args []string) (string, error) {
	switch {
	case len(args) == 0:
		return "", nil
	case len(args) == 1:
		return args[0], nil
	case len(args) == 2:
		switch args[0] + " " + args[1] {
		case "export lean", "export go", "lean path":
			return args[0], nil
		}
	}
	return "", fmt.Errorf("error: help takes one command, got %q", strings.Join(args, " "))
}
