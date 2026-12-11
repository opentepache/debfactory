module example.com/prog

go 1.27.0

require (
	example.com/Upper v0.1.0
	example.com/a v1.0.0
	example.com/local v0.0.0-00010101000000-000000000000
	example.com/old v1.0.0
	example.com/unused v1.0.0 // indirect
)

replace example.com/old v1.0.0 => example.com/new v1.1.0

replace example.com/local => ./local
