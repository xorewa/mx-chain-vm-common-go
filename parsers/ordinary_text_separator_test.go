package parsers

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOrdinaryTextSeparatorFormatting(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name string
		text string
		want string
	}{
		{name: "leading separator", text: "@sample", want: "sample"},
		{name: "plain text", text: "sample", want: "sample"},
		{name: "empty text", text: "", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, trimLeadingSeparatorChar(tc.text))
		})
	}
}
