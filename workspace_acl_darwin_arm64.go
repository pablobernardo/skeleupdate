//go:build cgo

package skeleupdate

/*
#include <errno.h>
#include <sys/acl.h>

static int preparation_acl_status(int fd) {
	acl_t acl = acl_get_fd_np(fd, ACL_TYPE_EXTENDED);
	if (acl == NULL) {
		// On Darwin an unset extended ACL is reported as ENOENT.
		return errno == ENOENT ? 0 : (errno != 0 ? errno : EIO);
	}
	acl_free(acl);
	// Reject all ACLs, including entries set only to inherit.
	return EACCES;
}
*/
import "C"

import "syscall"

func init() {
	preparationACL = func(fd int) error {
		if status := C.preparation_acl_status(C.int(fd)); status != 0 {
			return syscall.Errno(status)
		}
		return nil
	}
}
