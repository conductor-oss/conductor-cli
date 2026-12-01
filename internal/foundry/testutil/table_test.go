package testutil

import (
	"reflect"
	"strings"
	"testing"
)

func TestTableCellsBoundaries(t *testing.T) {
	for _, output := range []string{
		"+-------+---+\n| A | B | C |\n+-------+---+\n",
		"┌───────┬───┐\n│ A │ B │ C │\n└───────┴───┘\n",
	} {
		rows, err := tableCells(output, false)
		separator := "|"
		if strings.HasPrefix(output, "┌") {
			separator = "│"
		}
		want := [][]string{{"A " + separator + " B", "C"}}
		if err != nil || !reflect.DeepEqual(rows, want) {
			t.Fatalf("%v %v", rows, err)
		}
	}
}

func TestTableCellsRejectAmbiguousFixtures(t *testing.T) {
	output := "+-----+\n| one |\n| two |\n+-----+\n"
	if _, err := tableCells(output, false); err == nil {
		t.Fatal("accepted multiline logical row")
	}
	if got := TableText(t, output); got != "one\ntwo\n" {
		t.Fatal(got)
	}
	for _, malformed := range []string{
		"+-----+\n| one |\n",
		"+-----+\n| longer |\n+-----+\n",
		"+-----+\n| one +\n+-----+\n",
	} {
		if _, err := tableCells(malformed, false); err == nil {
			t.Fatalf("accepted malformed table: %q", malformed)
		}
	}
}
