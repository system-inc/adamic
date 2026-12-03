// adamic-apple-bindings generates bindings using the selected Apple SDK's clang.
package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/system-inc/adamic/internal/apple/generate"
)

func main() {
	if runError := run(os.Args[1:]); runError != nil {
		fmt.Fprintln(os.Stderr, "adamic-apple-bindings:", runError)
		os.Exit(1)
	}
}
func run(arguments []string) error {
	directory := ""
	sdk := "macosx"
	platform := ""
	clang := "clang"
	umbrella := ""
	headerRoot := ""
	names := []string{}
	// Accept flags after framework operands, as documented by the command's API.
	for index := 0; index < len(arguments); index++ {
		arg := arguments[index]
		switch arg {
		case "-o", "-sdk", "-platform", "-clang", "-umbrella", "-headers":
			if index+1 == len(arguments) {
				return fmt.Errorf("%s needs a value", arg)
			}
			index++
			value := arguments[index]
			switch arg {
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
			if strings.HasPrefix(arg, "-") {
				return fmt.Errorf("unknown flag %s", arg)
			}
			names = append(names, arg)
		}
	}
	if directory == "" || len(names) == 0 {
		return fmt.Errorf(
			"usage: adamic-apple-bindings <framework>... -o <directory> [-sdk macosx] [-platform macos] [-umbrella file -headers framework-directory]",
		)
	}
	if headerRoot == "" {
		output, fromSdkError := generate.FromSDK(context.Background(), sdk, platform, names)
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
		defer os.Remove(file.Name())
		for _, name := range names {
			if _, fprintfError := fmt.Fprintf(file, "#import <%s/%s.h>\n", name, name); fprintfError != nil {
				file.Close()
				return fprintfError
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
