package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/Double-Cloth/NetSentinel/backend/internal/volume"
)

func main() {
	if len(os.Args) < 2 || os.Args[1] != "backup" && os.Args[1] != "restore" {
		fmt.Fprintln(os.Stderr, "用法: volume backup|restore -data-dir /data -archive /backup/snapshot.tar.gz")
		os.Exit(2)
	}
	command := os.Args[1]
	options := flag.NewFlagSet(command, flag.ExitOnError)
	dataDir := options.String("data-dir", "/data", "数据卷挂载目录")
	archive := options.String("archive", "", "备份文件路径")
	options.Parse(os.Args[2:])
	if *archive == "" || options.NArg() != 0 {
		options.Usage()
		os.Exit(2)
	}
	var err error
	if command == "backup" {
		err = volume.Backup(*dataDir, *archive)
	} else {
		err = volume.Restore(*archive, *dataDir)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("完成:", command)
}
