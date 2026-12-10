package render

import (
	"bytes"
	"testing"
)

func TestTableLayout(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode Mode
		want string
	}{
		{
			name: "ascii",
			mode: Mode{ASCII: true},
			want: "+------+-------+\n" +
				"| NAME | STATE |\n" +
				"+------+-------+\n" +
				"| a    | READY |\n" +
				"+------+-------+\n" +
				"| beta | -     |\n" +
				"+------+-------+\n",
		},
		{
			name: "unicode",
			want: "┌──────┬───────┐\n" +
				"│ NAME │ STATE │\n" +
				"├──────┼───────┤\n" +
				"│ a    │ READY │\n" +
				"├──────┼───────┤\n" +
				"│ beta │ -     │\n" +
				"└──────┴───────┘\n",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := table(&out, []string{"NAME", "STATE"}, [][]string{{"a", "READY"}, {"beta", "-"}}, tc.mode); err != nil {
				t.Fatal(err)
			}
			if out.String() != tc.want {
				t.Fatalf("want:\n%sgot:\n%s", tc.want, out.String())
			}
		})
	}
}

func TestTableWrappedMultilineCellsWithoutHeaders(t *testing.T) {
	var out bytes.Buffer
	mode := Mode{ASCII: true, Out: Display{Width: 12}, Options: Options{NoHeaders: true}}
	if err := table(&out, []string{"MESSAGE"}, [][]string{{"abcdefghij\nnext"}}, mode); err != nil {
		t.Fatal(err)
	}
	want := "+----------+\n" +
		"| abcdefgh |\n" +
		"| ij       |\n" +
		"| next     |\n" +
		"+----------+\n"
	if out.String() != want {
		t.Fatalf("want:\n%sgot:\n%s", want, out.String())
	}
}

func TestEmptyTableWithoutHeaders(t *testing.T) {
	var out bytes.Buffer
	if err := table(&out, []string{"NAME"}, nil, Mode{Options: Options{NoHeaders: true}}); err != nil || out.Len() != 0 {
		t.Fatalf("empty table: %q, %v", out.String(), err)
	}
}
