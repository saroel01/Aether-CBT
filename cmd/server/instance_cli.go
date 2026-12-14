package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/saroel01/aether-cbt/internal/ops"
)

func runInstanceBackupCLI(args []string) int {
	fs := flag.NewFlagSet("backup-instance", flag.ContinueOnError)
	src := fs.String("data-dir", "", "Folder yang memuat cbt_aether.db, queue/, dan soal/")
	output := fs.String("output", "", "Berkas .tar.gz baru di luar folder data")
	offline := fs.Bool("offline", false, "Konfirmasi: semua proses penulis pada folder data telah dihentikan")
	if fs.Parse(args) != nil {
		return 2
	}
	if !*offline || *src == "" || *output == "" || fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "Hentikan aplikasi dan semua penulis, lalu gunakan backup-instance --offline --data-dir PATH --output FILE.tar.gz.")
		return 2
	}
	m, err := ops.BackupInstance(*src, *output, AppVersion)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Cadangan gagal:", err)
		return 1
	}
	fmt.Printf("Cadangan instans terverifikasi: %s (%d entri, %s)\n", *output, len(m.Entries), m.CreatedAt)
	return 0
}

func runInstanceRestoreCLI(args []string) int {
	fs := flag.NewFlagSet("restore-instance", flag.ContinueOnError)
	from := fs.String("from", "", "Berkas .tar.gz hasil backup-instance")
	target := fs.String("data-dir", "", "Folder data BARU yang belum ada")
	if fs.Parse(args) != nil {
		return 2
	}
	if *from == "" || *target == "" || fs.NArg() != 0 {
		fmt.Fprintln(os.Stderr, "Gunakan restore-instance --from FILE.tar.gz --data-dir FOLDER_BARU. Jangan gunakan folder data aktif.")
		return 2
	}
	m, err := ops.RestoreInstance(*from, *target)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Pemulihan gagal:", err)
		return 1
	}
	fmt.Printf("Instans dipulihkan dan SQLite terverifikasi: %s (%d entri). Belum diaktifkan.\n", *target, len(m.Entries))
	return 0
}
