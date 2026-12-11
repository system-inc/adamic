// adamic-apple-bindings generates bindings using the selected Apple SDK's clang.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/system-inc/adamic/go/internal/apple/generate"
)

func main() {
	if runError := run(os.Args[1:]); runError != nil {
		// Ignored: a failed write leaves nowhere to say why, and the exit status below already says the run failed.
		fmt.Fprintln(os.Stderr, "adamic-apple-bindings:", runError)
		os.Exit(1)
	}
}

// run generates the bindings its arguments ask for. A temporary umbrella header it writes is removed before it
// returns, and a removal that fails is its error when nothing else failed first.
func run(arguments []string) (runError error) {
	directory := ""
	sdk := "macosx"
	platform := ""
	clang := "clang"
	umbrella := ""
	headerRoot := ""
	names := []string{}
	// Accept flags after framework operands, as documented by the command's API.
	for index := 0; index < len(arguments); index++ {
		argument := arguments[index]
		switch argument {
		case "-o", "-sdk", "-platform", "-clang", "-umbrella", "-headers":
			if index+1 == len(arguments) {
				return fmt.Errorf("%s needs a value", argument)
			}
			index++
			value := arguments[index]
			switch argument {
			case "-o":
				directory = value
			case "-sdk":
				sdk = value
			case "-platform":
				platform = value
			case "-clang":
				clang = value
			case "-umbrella":
				umbrella = value
			case "-headers":
				headerRoot = value
			}
		default:
			if strings.HasPrefix(argument, "-") {
				return fmt.Errorf("unknown flag %s", argument)
			}
			names = append(names, argument)
		}
	}
	if directory == "" || len(names) == 0 {
		return fmt.Errorf(
			"usage: adamic-apple-bindings <framework>... -o <directory> [-sdk macosx] [-platform macos] [-umbrella file -headers framework-directory]",
		)
	}
	if headerRoot == "" {
		output, fromSdkError := generate.FromSdk(context.Background(), sdk, platform, names)
		if fromSdkError != nil {
			return fromSdkError
		}
		return output.Write(directory)
	}
	// Fixture headers, outside any SDK.
	if platform == "" {
		platform = "macos"
	}
	configuration, frameworkConfigurationError := generate.FrameworkConfiguration(headerRoot, platform, names)
	if frameworkConfigurationError != nil {
		return frameworkConfigurationError
	}
	if umbrella == "" {
		file, temporaryFileError := os.CreateTemp("", "adamic-apple-*.h")
		if temporaryFileError != nil {
			return temporaryFileError
		}
		defer func() {
			if removeError := os.Remove(file.Name()); removeError != nil && runError == nil {
				runError = fmt.Errorf("removing the umbrella header: %w", removeError)
			}
		}()
		for _, name := range names {
			if _, fprintfError := fmt.Fprintf(file, "#import <%s/%s.h>\n", name, name); fprintfError != nil {
				return errors.Join(fprintfError, file.Close())
			}
		}
		if closeError := file.Close(); closeError != nil {
			return closeError
		}
		umbrella = file.Name()
	} else {
		configuration.Umbrella = filepath.Base(umbrella)
	}
	clangArguments := append(generate.ClangArguments(), "-fobjc-runtime=macosx-10.13", "-F", headerRoot, umbrella)
	output, runClangError := generate.RunClang(context.Background(), clang, clangArguments, configuration)
	if runClangError != nil {
		return runClangError
	}
	return output.Write(directory)
}
