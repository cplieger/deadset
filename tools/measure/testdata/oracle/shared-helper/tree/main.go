package main

func main() {}

func first() int { return helper() + 1 }

func second() int { return helper() + 2 }

func helper() int { return 40 }
