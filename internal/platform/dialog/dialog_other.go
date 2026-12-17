//go:build !windows

package dialog

import (
	"fmt"
	"os"
)

// Fatal écrit l'erreur sur la sortie d'erreur puis quitte.
func Fatal(title, msg string) {
	fmt.Fprintf(os.Stderr, "%s\n%s\n", title, msg)
	os.Exit(1)
}
