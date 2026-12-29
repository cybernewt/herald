// Package modules lists the modules herald runs.
package modules

import (
	"github.com/cybernewt/herald/internal/module"
	"github.com/cybernewt/herald/internal/modules/site"
)

// Publishers lists the modules that put the posts somewhere, in the order they run.
func Publishers() []module.Publisher {
	return []module.Publisher{
		site.New(),
	}
}

// Announcers lists the modules that tell people about new posts. Add yours here.
func Announcers() []module.Announcer {
	return []module.Announcer{}
}
