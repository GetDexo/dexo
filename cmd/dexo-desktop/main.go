// dexo-desktop launches the existing dxo UI service in an app-style browser window.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"

	"github.com/GetDexo/dexo/internal/desktop"
)

func main() {
	self, err := os.Executable()
	if err == nil {
		var path string
		var args []string
		path, args, err = desktop.CLICommand(self, runtime.GOOS)
		if err == nil {
			cmd := exec.Command(path, args...)
			cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
			err = cmd.Run()
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "dexo-desktop:", err)
		os.Exit(1)
	}
}
