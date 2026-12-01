package main

import rego.v1

zone := "Asia/Kolkata"

# Only writ serve knows when an apply starts, so under conftest this rule never denies.

# METADATA
# title: Block prod applies during weekday business hours
# description: Refuses applies to prod between 09:00 and 16:00 Asia/Kolkata, Monday through Friday.
deny_window contains msg if {
	decision == "apply"
	environment == "prod"
	now := time.parse_rfc3339_ns(input.writ.now)
	time.weekday([now, zone]) in {"Monday", "Tuesday", "Wednesday", "Thursday", "Friday"}
	[hour, _, _] := time.clock([now, zone])
	hour >= 9
	hour < 16
	msg := sprintf("no applies to prod from 09:00 to 16:00 %s, Monday to Friday", [zone])
}
