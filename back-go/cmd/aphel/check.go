package main

import (
	"context"
	"fmt"
	"os"

	"aphel/cli"
	"aphel/isolation"
	"aphel/tenancy"
)

func checkIsolation(ctx context.Context, call *cli.Call, control *tenancy.Control) error {
	directory, err := tenancy.Load(ctx, control)
	if err != nil {
		return err
	}
	outcomes, err := isolation.Check(ctx, control, dispatcher(call, control, directory, tenancy.NewRuntimes(control)))
	if err != nil {
		return err
	}
	isolated := true
	for _, outcome := range outcomes {
		label := "ok  "
		if !outcome.Passed {
			label, isolated = "FAIL", false
		}
		call.Printf("%s %s: %s\n", label, outcome.Name, outcome.Detail)
	}
	if !isolated {
		fmt.Fprintln(os.Stderr, "Isolation check failed.")
		return cli.ErrReported
	}
	call.Printf("Tenants are isolated.\n")
	return nil
}
