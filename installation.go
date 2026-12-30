//go:build darwin || linux

package skeleupdate

import installation "github.com/pablobernardo/skeleupdate/internal/install"

func init() { inspectInstallation = inspectLocalInstallation }

func inspectLocalInstallation(cfg InspectConfig) (InstallationInfo, bool, error) {
	status, record, err := installation.Classify(installation.Layout(cfg))
	if err == installation.ErrLayout {
		return InstallationInfo{Status: Inconsistent}, false, nil
	}
	if err != nil {
		return InstallationInfo{}, false, err
	}
	info := InstallationInfo{Status: publicInstallationStatus(status), ActiveTag: record.Active(), PreviousTag: record.Previous()}
	return info, status == installation.Managed && record.UsesBoundFormat(), nil
}

func publicInstallationStatus(status installation.LayoutStatus) InstallationStatus {
	switch status {
	case installation.Absent:
		return Absent
	case installation.Managed:
		return Managed
	case installation.RecoveryRequired:
		return RecoveryRequired
	case installation.Inconsistent:
		return Inconsistent
	default:
		return 0
	}
}
