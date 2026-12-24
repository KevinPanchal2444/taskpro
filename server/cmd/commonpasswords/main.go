// Command commonpasswords makes the filter that server/internal/identity/common holds. It reads a list with one password
// in each line and is run by hand, from the root of the repository, when the list changes. The present list is the one
// in github.com/ccojocar/zxcvbn-go v1.0.4:
//
//	jq -r '.List[]' "$(go env GOMODCACHE)/github.com/ccojocar/zxcvbn-go@v1.0.4/data/data/Passwords.json" | go run ./server/cmd/commonpasswords
package main

import (
	"bufio"
	"log"
	"os"
	"unicode/utf8"

	"github.com/KevinPanchal2444/taskpro/server/internal/identity"
	"github.com/KevinPanchal2444/taskpro/server/internal/identity/common"
)

func main() {
	var list []string
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		if utf8.RuneCountInString(lines.Text()) >= identity.ShortestEver { // shorter ones are refused anyway
			list = append(list, lines.Text())
		}
	}
	if err := lines.Err(); err != nil {
		log.Fatal(err)
	}
	if len(list) == 0 {
		log.Fatal("the input has no password that is long enough; expected a list with one in each line")
	}
	if err := os.WriteFile("server/internal/identity/common/common.bin", common.Filter(list), 0o600); err != nil {
		log.Fatal(err)
	}
	log.Printf("%d passwords", len(list))
}
