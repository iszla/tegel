package main

import (
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/charmbracelet/huh"

	"github.com/iszla/tegel/cmd/tegel/kit"
)

// kitNotice is said wherever kits are listed or added.
const kitNotice = "Kits are a starting point and not production ready."

// acceptKits shows what a kit is, and goes on only when the person says
// so: in a terminal by answering, elsewhere with --yes.
func acceptKits(kits []*kit.Kit, yes bool, stdin io.Reader, stdout, stderr io.Writer, tty console) error {
	if len(kits) == 0 {
		return nil
	}
	ids := make([]string, len(kits))
	for i, k := range kits {
		ids[i] = k.ID
	}
	fmt.Fprintf(stderr, `
WARNING: %s
The kits (%s) are copied into the service as source code that is yours
from then on. They are tested only by their own tests, have not been
reviewed against any business's rules or laws, and will change. Read the
code and test it for what you use it for before anyone relies on it.

`, kitNotice, strings.Join(ids, ", "))
	if yes {
		return nil
	}
	if !tty.interactive {
		return errors.New("kits not added: pass --yes to accept that they are a starting point and not production ready")
	}
	ok := false
	err := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().Title("Add the kits as a starting point?").Affirmative("Yes").Negative("No").Value(&ok),
	)).WithInput(stdin).WithOutput(stdout).WithAccessible(tty.accessible).Run()
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("kits not added")
	}
	return nil
}
