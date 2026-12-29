package main

import (
	"encoding/json"
	"fmt"
	"os"
)

func main() {
	args := os.Args
	switch {
	case len(args) == 5 && args[1] == "verify":
		manifest, err := os.ReadFile(args[3])
		if err == nil {
			var signature []byte
			signature, err = os.ReadFile(args[4])
			if err == nil {
				err = verifySignature(args[2], manifest, signature)
			}
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case len(args) == 2 && args[1] == "apply" && os.Geteuid() == 0:
		apply()
	case len(args) == 2 && (args[1] == "status" || args[1] == "check") && os.Geteuid() != 0:
		_ = json.NewEncoder(os.Stdout).Encode(update(args[1], ""))
	case len(args) == 3 && args[1] == "install" && versionPattern.MatchString(args[2]) && os.Geteuid() != 0:
		_ = json.NewEncoder(os.Stdout).Encode(update(args[1], args[2]))
	default:
		os.Exit(2)
	}
}
