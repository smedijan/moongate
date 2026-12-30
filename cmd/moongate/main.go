// moongate provides guidance and tools for working across repositories.
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/smedijan/moongate/internal/command"
)

func main() {
	if err := command.NewRoot().Execute(); err != nil {
		if !errors.Is(err, command.ErrReported) {
			fmt.Fprintln(os.Stderr, err)
		}
		os.Exit(1)
	}
}
