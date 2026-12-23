// SPDX-License-Identifier: Unlicense OR MIT

//go:build ((linux && !android) || freebsd) && !nowayland

#define _GNU_SOURCE
#include <fcntl.h>
#include <sys/mman.h>
#include <unistd.h>
#include <wayland-client.h>
#include "_cgo_export.h"

const struct wl_buffer_listener gio_buffer_listener = {
	.release = gio_onBufferRelease,
};

// gio_shm_open returns a file descriptor for size bytes of shared memory, or -1.
int gio_shm_open(off_t size) {
#ifdef __linux__
	int fd = memfd_create("gio-frame", MFD_CLOEXEC);
#else
	int fd = shm_open(SHM_ANON, O_RDWR | O_CLOEXEC, 0600);
#endif
	if (fd < 0) {
		return -1;
	}
	if (ftruncate(fd, size) < 0) {
		close(fd);
		return -1;
	}
	return fd;
}
