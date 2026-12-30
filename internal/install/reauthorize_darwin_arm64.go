package install

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/pablobernardo/skeleupdate/internal/download"
)

// reauthorizeVersions checks the registered versions in the borrowed versions
// directory. The caller retains exclusion and owns closing the directory.
// Only an update whose pending version is absent may lack pending evidence.
// errs must bind the root sentinel pointers.
func reauthorizeVersions(ctx context.Context, versions *os.File, policy PreparedPolicy, record Record, errs download.Errors) error {
	for _, tag := range []string{record.Active(), record.Previous(), record.Pending()} {
		if tag == "" {
			continue
		}
		tagPolicy := policy.ForInstallationTag(tag)
		if tag == record.Pending() && record.Active() != "" {
			vacancy := requireVacantEntry(versions, tag)
			if vacancy == nil {
				if _, err := tagPolicy.archiveLimit(errs); err != nil {
					return err
				}
				continue // Classification already required current to select Active.
			}
			if !errors.Is(vacancy, os.ErrExist) {
				return vacancy
			}
		}
		if err := ReauthorizeVersion(ctx, versions, tagPolicy, errs); err != nil {
			return fmt.Errorf("skeleupdate: reauthorize version %q: %w", tag, err)
		}
	}
	return ctx.Err()
}
