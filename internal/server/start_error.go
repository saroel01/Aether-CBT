package server

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/saroel01/aether-cbt/internal/config"
	"github.com/saroel01/aether-cbt/internal/ops"
)

// ErrPortNotAllowed is returned when the system keeps the port for administrators.
var ErrPortNotAllowed = errors.New("port needs administrator rights")

// ErrAddressGone is returned when this computer no longer has the configured address.
var ErrAddressGone = errors.New("address is not on this computer")

func listenError(port int, err error) error {
	kind := ErrPortInUse
	switch {
	case errors.Is(err, fs.ErrPermission):
		kind = ErrPortNotAllowed
	case errors.Is(err, errAddrNotAvailable):
		kind = ErrAddressGone
	}
	return fmt.Errorf("%w: port %d: %w", kind, port, err)
}

// StartErrorMessage says in plain words why the server did not start and what helps.
func StartErrorMessage(err error, cfg *config.Config) string {
	switch {
	case errors.Is(err, ErrPortInUse):
		return fmt.Sprintf("Port %s sedang dipakai aplikasi lain. Tutup aplikasi itu, atau pakai port lain.", cfg.Port)
	case errors.Is(err, ErrPortNotAllowed):
		return fmt.Sprintf("Port %s tidak boleh dipakai di komputer ini. Pakai port lain, misalnya 3000.", cfg.Port)
	case errors.Is(err, ErrAddressGone):
		return fmt.Sprintf("Alamat %s tidak ada lagi di komputer ini. Di Pengaturan, pilih semua perangkat di jaringan.", cfg.Host)
	}
	if free, total, diskErr := ops.DiskSpace(filepath.Dir(cfg.DatabaseURL)); diskErr == nil && total > 0 && free < 20<<20 {
		return "Ruang disk habis, jadi data ujian tidak dapat dibuka. Hapus berkas yang tidak dipakai, lalu nyalakan lagi."
	}
	return "Server tidak dapat dinyalakan. Rinciannya: " + strings.TrimSpace(err.Error())
}
