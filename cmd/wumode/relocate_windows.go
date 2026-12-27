package main

func relocationLock(dir, slot string) (func(), error) { return writerLock(dir, "hub-relocation/"+slot) }
