package main

import (
	"errors"
	"fmt"
)

// signature is what Windows says about a file's digital signature: "Valid", "NotSigned", "HashMismatch", ... or "Unknown"
// when the question could not be answered, and the subject of the certificate that signed it.
type signature struct{ status, subject string }

// updatePolicy decides whether an update may replace the installed program. Once the installed program is validly signed, the
// update must be validly signed by the SAME publisher (a signature from anyone else, however valid, is not an update from us),
// and if the installed program's signature cannot be checked at all the update is refused rather than waved through.
// Releases that are not signed (all of them, until the project has a signing certificate) may update each other.
func updatePolicy(installed, update signature) error {
	switch installed.status {
	case "Valid":
		// carry on: the update has to match
	case "NotSigned":
		return nil // not signed today: nothing to protect yet
	default:
		// Unknown, or a signature that is there but no longer good (expired, revoked, damaged): never a reason to take a weaker update.
		return errors.New("could not confirm the installed program's code signature (" + installed.status + "), so the update was not installed")
	}
	if update.status != "Valid" {
		return fmt.Errorf("this installation is code-signed but the update is not (%s), so it was not installed", update.status)
	}
	if installed.subject == "" || update.subject != installed.subject {
		return errors.New("the update is signed by a different publisher than this installation, so it was not installed")
	}
	return nil
}
