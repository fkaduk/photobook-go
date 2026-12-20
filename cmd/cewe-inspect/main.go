package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"

	"photobook/internal/cewe"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(arguments []string, output io.Writer) (resultErr error) {
	flags := flag.NewFlagSet("cewe-inspect", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configPath := flags.String("config", "", "path to tc_config.xml")
	productsPath := flags.String("products", "", "path to tc_fotobook.xml")
	templatesPath := flags.String("templates", "", "path to the CEWE Templates directory")
	binding := flags.String("binding", "", "binding value, for example hardcover")
	paper := flags.String("paper", "", "paper value, for example fotopaper-matte")
	format := flags.String("format", "", "format value, for example large_square")
	pageCount := flags.Int("pages", 0, "interior page count")
	listProducts := flags.Bool("list", false, "list available products instead of calculating geometry")
	validateCatalog := flags.Bool("validate", false, "calculate every supported product and page count")
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if *configPath == "" || *productsPath == "" || *templatesPath == "" || !*listProducts && !*validateCatalog && (*binding == "" || *paper == "" || *format == "" || *pageCount == 0) {
		return errors.New("usage: cewe-inspect -config tc_config.xml -products tc_fotobook.xml -templates Templates -binding hardcover -paper fotopaper-matte -format large_square -pages 30")
	}
	configFile, err := os.Open(*configPath)
	if err != nil {
		return fmt.Errorf("open CEWE config: %w", err)
	}
	defer func() { resultErr = errors.Join(resultErr, configFile.Close()) }()
	productsFile, err := os.Open(*productsPath)
	if err != nil {
		return fmt.Errorf("open CEWE products: %w", err)
	}
	defer func() { resultErr = errors.Join(resultErr, productsFile.Close()) }()

	var templates fs.FS = os.DirFS(*templatesPath)
	catalog, err := cewe.Load(configFile, productsFile, templates)
	if err != nil {
		return err
	}
	encoder := json.NewEncoder(output)
	encoder.SetIndent("", "  ")
	value := any(catalog.Products())
	if *validateCatalog {
		productCount := 0
		specificationCount := 0
		for _, product := range catalog.Products() {
			productCount++
			for _, pages := range product.PageCounts {
				selection := cewe.Selection{Binding: product.Binding, Paper: product.Paper, Format: product.Format, PageCount: pages}
				if _, err := catalog.CreateParameters(selection); err != nil {
					return fmt.Errorf("validate %s at %d pages: %w", product.AlbumID, pages, err)
				}
				specificationCount++
			}
		}
		value = map[string]int{"Products": productCount, "Specifications": specificationCount}
	} else if !*listProducts {
		parameters, err := catalog.CreateParameters(cewe.Selection{
			Binding:   cewe.Binding(*binding),
			Paper:     cewe.Paper(*paper),
			Format:    cewe.Format(*format),
			PageCount: *pageCount,
		})
		if err != nil {
			return err
		}
		value = parameters
	}
	if err := encoder.Encode(value); err != nil {
		return fmt.Errorf("write CEWE production spec: %w", err)
	}
	return nil
}
