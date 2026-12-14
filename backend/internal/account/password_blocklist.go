package account

import (
	"bufio"
	_ "embed"
	"strings"
)

//go:embed common-passwords.txt
var bundledPasswords string

func init() {
	scanner := bufio.NewScanner(strings.NewReader(bundledPasswords))
	for scanner.Scan() {
		passwordBlocklist[strings.ToLower(scanner.Text())] = true
	}
}
