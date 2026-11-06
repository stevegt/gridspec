package main

import ("fmt"; "os"; "strconv")

func evaluate(effect, count int) (int, int, int64) { switch effect {
case 0: { statuses := []int{1}; if count >= len(statuses) { count = 0 }; return statuses[count], 0, 0 }
case 1: { statuses := []int{1}; if count >= len(statuses) { count = 0 }; return statuses[count], 0, 0 }
case 2: { statuses := []int{1}; if count >= len(statuses) { count = 0 }; return statuses[count], 0, 0 }
}; return 0, 0, 0 }
func main() { if len(os.Args) != 3 { os.Exit(2) }; effect, e1 := strconv.Atoi(os.Args[1]); count, e2 := strconv.Atoi(os.Args[2]); if e1 != nil || e2 != nil || count < 0 { os.Exit(2) }; status, kind, value := evaluate(effect, count); fmt.Printf("%d %d %d\n", status, kind, value) }
