package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/iobrasil/cnpj/internal/screening"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	err := run(ctx, os.Args[1:])
	cancel()
	if err != nil && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, "enrich:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("enrich", flag.ContinueOnError)
	input := flags.String("input", "", "arquivo JSON Lines de uma fonte complementar")
	dir := flags.String("data", "", "diretório de dados do servidor")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *input == "" || *dir == "" || flags.NArg() != 0 {
		return errors.New("uso: enrich -input ARQUIVO.jsonl -data DIR")
	}
	f, err := os.Open(*input)
	if err != nil {
		return err
	}
	defer f.Close()
	return screening.Import(ctx, *dir, f)
}
