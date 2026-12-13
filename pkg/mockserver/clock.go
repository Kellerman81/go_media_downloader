package main

import "time"

// nowFunc is the clock (tests set it).
var nowFunc = time.Now

func timeHours(n int) time.Duration { return time.Duration(n) * time.Hour }
