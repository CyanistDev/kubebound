// Command kubebound-files is the storage explorer's helper (internal/files/fileserver): a short-lived pod runs it
// to serve one volume at /data. It is kept apart from the kubebound program so it starts fast and stays small.
package main

import (
	"context"
	"log/slog"
	"os"

	"kubebound/internal/files/fileserver"
)

func main() {
	if err := fileserver.Serve(context.Background(), ":8080", "/data", os.Getenv("FILES_TOKEN"), fileserver.IdleTime); err != nil {
		slog.Error("kubebound-files stopped", "error", err)
		os.Exit(1)
	}
}
