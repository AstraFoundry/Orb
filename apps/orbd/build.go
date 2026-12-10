package main

// buildVersion is the release stamped into orbd's discovery record.
// Packaged builds set it with -X main.buildVersion. Development stays "dev".
// A host compares the file identity, not this string, unless both sides carry
// a real release version.
var buildVersion = "dev"
