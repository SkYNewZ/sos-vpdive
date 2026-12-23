package assistant

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestAddPersonOnce(t *testing.T) {
	var c Conversation
	for _, ref := range []string{"a@example.org", "campagne:cm91eA", "a@example.org", "campagne:cm91eA"} {
		c.AddPerson(Person{Ref: ref})
	}
	assert.Equal(t, []Person{{Ref: "a@example.org"}, {Ref: "campagne:cm91eA"}}, c.People)
}
