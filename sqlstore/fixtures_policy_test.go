package sqlstore

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

type fakeReporter struct{ fatal, skipped string }

func (f *fakeReporter) Helper() {}
func (f *fakeReporter) Fatalf(format string, args ...any) {
	f.fatal = fmt.Sprintf(format, args...)
}
func (f *fakeReporter) Skipf(format string, args ...any) {
	f.skipped = fmt.Sprintf(format, args...)
}

func TestAContainerThatCannotStartFailsWhenDockerIsRequired(t *testing.T) {
	t.Setenv("CRUNNER_REQUIRE_DOCKER", "1")
	r := &fakeReporter{}
	failOrSkip(r, "container is not available: %v", "boom")
	assert.Equal(t, "container is not available: boom", r.fatal)
	assert.Empty(t, r.skipped)
}

func TestAContainerThatCannotStartIsSkippedWithoutTheVariable(t *testing.T) {
	t.Setenv("CRUNNER_REQUIRE_DOCKER", "")
	r := &fakeReporter{}
	failOrSkip(r, "container is not available: %v", "boom")
	assert.Equal(t, "container is not available: boom", r.skipped)
	assert.Empty(t, r.fatal)
}
