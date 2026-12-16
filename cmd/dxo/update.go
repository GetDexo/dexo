package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/GetDexo/dexo/internal/updatecheck"
)

func runUpdate(ctx context.Context, args []string, out io.Writer, check func(context.Context, string) (updatecheck.Result, error)) error {
	if len(args) == 0 || args[0] != "check" {
		return errors.New("usage: dxo update check [-json]")
	}
	f := flag.NewFlagSet("update check", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	jsonOutput := f.Bool("json", false, "print JSON")
	if err := f.Parse(args[1:]); err != nil || f.NArg() != 0 {
		return errors.New("usage: dxo update check [-json]")
	}
	result, err := check(ctx, version)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return json.NewEncoder(out).Encode(result)
	}
	switch result.Status {
	case "update_available":
		_, err = fmt.Fprintf(out, "Dexo %s is available (installed %s).\n%s\n", result.LatestVersion, result.CurrentVersion, result.ReleaseURL)
	case "up_to_date":
		_, err = fmt.Fprintf(out, "Dexo %s is up to date.\n", result.CurrentVersion)
	case "ahead":
		_, err = fmt.Fprintf(out, "Installed Dexo %s is newer than the latest public release %s.\n", result.CurrentVersion, result.LatestVersion)
	case "unknown":
		_, err = fmt.Fprintf(out, "Installed build %s cannot be compared with the latest public release %s.\n%s\n", result.CurrentVersion, result.LatestVersion, result.ReleaseURL)
	default:
		return errors.New("invalid update check result")
	}
	return err
}
