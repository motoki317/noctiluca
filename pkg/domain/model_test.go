package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAppendAttachmentReferences(t *testing.T) {
	for _, tc := range []struct {
		name        string
		text        string
		attachments []Attachment
		want        string
	}{
		{
			name: "nil attachments",
			text: "message\n",
			want: "message\n",
		},
		{
			name:        "empty attachments",
			text:        "message",
			attachments: []Attachment{},
			want:        "message",
		},
		{
			name: "multiple attachments",
			text: "message",
			attachments: []Attachment{
				{Ref: "ref-2", Name: `photo "two".png`, MIMEType: "image/png"},
				{Ref: "ref-1", Name: "notes.txt"},
			},
			want: "message\n\nAttachment references (use the messaging tools to download):\n" +
				`[{"Ref":"ref-2","Name":"photo \"two\".png","MIMEType":"image/png"},{"Ref":"ref-1","Name":"notes.txt","MIMEType":""}]`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, err := AppendAttachmentReferences(tc.text, tc.attachments)
			require.NoError(t, err)
			require.Equal(t, tc.want, text)
		})
	}
}
