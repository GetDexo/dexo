package main

import (
	"context"
	"fmt"
	"os"

	"github.com/GetDexo/dexo/internal/bridge"
)

func main() {
	if err := bridge.Run(context.Background(), os.Stdin, os.Stdout, bridge.Config{StateDir: os.Getenv("DEXO_HOME")}); err != nil {
		fmt.Fprintln(os.Stderr, "dexo native host:", err)
		os.Exit(1)
	}
}
