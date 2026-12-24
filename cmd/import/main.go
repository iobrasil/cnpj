// Command import publishes a local Receita manifest as a registry snapshot.
package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"

	"github.com/iobrasil/cnpj/internal/importer"
)

func main() {
	manifest := flag.String("manifest", "", "caminho do latest.json gerado pelo coletor")
	data := flag.String("data", "", "diretório para as versões do cadastro")
	flag.Parse()
	if *manifest == "" || *data == "" || flag.NArg() != 0 {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	err := importer.Run(ctx, *manifest, *data)
	stop()
	if err != nil {
		log.Fatalf("falha na importação: %v", err)
	}
}
