package markdown_inline

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type inlineMutation struct{ name, file, from, to string }

func (mutation inlineMutation) buildLowered(dir string) error {
	for _, name := range []string{"main.ts", "inline.ts", "classes.ts"} {
		data, readError := os.ReadFile(name)
		if readError != nil {
			return readError
		}
		if name == mutation.file {
			if strings.Count(string(data), mutation.from) != 1 {
				return fmt.Errorf("%s must change one site", mutation.name)
			}
			data = []byte(strings.Replace(string(data), mutation.from, mutation.to, 1))
		}
		if inlineWriteError := inlineWrite(dir, name, data); inlineWriteError != nil {
			return inlineWriteError
		}
	}
	return buildInlineProgram(filepath.Join(dir, "main.ts"), dir)
}
