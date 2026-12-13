package main

import (
	"flag"
	"fmt"
	"os"
	"os/signal"

	"zk-attendance-admin-recovery/internal/zk"
	"zk-attendance-admin-recovery/internal/zk/fakedev"
)

// fakedev is a loopback terminal for testing the app without hardware:
//
//	go run ./cmd/fakedev -users 72 -key 0
//
// then point the app at 127.0.0.1:4370.
func main() {
	port := flag.Int("port", 4370, "TCP port to listen on")
	users := flag.Int("users", 72, "user record size the fake reports: 28 or 72")
	key := flag.Uint("key", 0, "comm key the fake requires")
	flag.Parse()

	s := fakedev.New(*users, uint32(*key))
	for _, u := range []zk.User{
		{UID: 1, UserID: "1001", Name: "Ali Rezaei", Privilege: 0, Password: "1234", Card: 778899, GroupID: "1"},
		{UID: 2, UserID: "1002", Name: "Sara Ahmadi", Privilege: 14, Password: "9999", Card: 5, GroupID: "1"},
		{UID: 3, UserID: "1003", Name: "Mohammad Karimi", Privilege: 2, Password: "0000", GroupID: "1"},
	} {
		if err := s.AddUser(u); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	}
	p, err := s.Start(fmt.Sprintf("127.0.0.1:%d", *port))
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("fake ZKTeco device on 127.0.0.1:%d, %d-byte records, comm key %d\n", p, *users, *key)
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt)
	<-c
	s.Close()
}
