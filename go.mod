module github.com/caffinatedchicken/nest

go 1.24

require (
	golang.org/x/sys v0.35.0
	golang.org/x/term v0.34.0
)

replace (
	golang.org/x/sys => ./third_party/sys
	golang.org/x/term => ./third_party/term
)
