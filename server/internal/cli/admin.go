// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/store"
)

// stdin is where the admin commands read secrets from; tests replace it.
var stdin io.Reader = os.Stdin

const adminUsage = `Usage: sfm admin user create --email <email> --name <name> [--role admin|user] [--locale <tag>]
       sfm admin import <dir> --user <email> [--into <folder>] [--detach] [--dry-run]
       sfm admin reindex

reindex    rebuild the search index from the database

user create reads the password from standard input (its first line; typed without echo on a
terminal), never from an argument: arguments show in ps.
`

// runAdmin executes "sfm admin <subcommand>". Exit codes as in Run.
func runAdmin(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	switch {
	case len(args) >= 2 && args[0] == "user" && args[1] == "create":
		return adminUserCreate(ctx, args[2:], getenv, stdout, stderr)
	case len(args) >= 1 && args[0] == "import":
		return adminImport(ctx, args[1:], getenv, stdout, stderr)
	case len(args) >= 1 && args[0] == "reindex":
		return adminReindexCommand(ctx, args[1:], getenv, stdout, stderr)
	}
	say(stderr, adminUsage)
	return 2
}

func adminUserCreate(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("user create", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { say(stderr, adminUsage) }
	email := fs.String("email", "", "e-mail address of the new user")
	name := fs.String("name", "", "display name of the new user")
	role := fs.String("role", string(auth.RoleUser), "admin or user")
	locale := fs.String("locale", "en", "BCP 47 language tag, such as pt-BR")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	switch {
	case fs.NArg() > 0:
		sayf(stderr, "sfm: unexpected argument %q\n\n%s", fs.Arg(0), adminUsage)
		return 2
	case *email == "":
		sayf(stderr, "sfm: --email is required\n\n%s", adminUsage)
		return 2
	case *name == "":
		sayf(stderr, "sfm: --name is required\n\n%s", adminUsage)
		return 2
	}
	cfg, ok := loadConfig(getenv, stderr)
	if !ok {
		return 2
	}
	password, err := readPassword(stdin, stderr)
	if err != nil {
		sayf(stderr, "sfm: %v\n", err)
		return 1
	}
	st, err := store.Open(ctx, cfg.DatabaseURL, cfg.DBConnectTimeout)
	if err != nil {
		sayf(stderr, "sfm: %v\n", err)
		return 1
	}
	defer st.Close()
	if cfg.AutoMigrate {
		if _, err := store.Migrate(ctx, cfg.DatabaseURL); err != nil {
			sayf(stderr, "sfm: %v\n", err)
			return 1
		}
	}
	a, err := newApp(cfg, st, slog.New(slog.DiscardHandler))
	if err != nil {
		sayf(stderr, "sfm: %v\n", err)
		return 1
	}
	u, err := a.auth.CreateUser(ctx, auth.NewUser{
		Email: *email, Name: *name, Password: password, Role: auth.Role(*role), Locale: *locale,
	})
	if err != nil {
		return reportError(stderr, err)
	}
	sayf(stdout, "created user %s %s (%s)\n", u.ID, u.Email, u.Role)
	return 0
}

// readPassword returns the first line of r without its line ending. On a terminal it asks for
// the password and does not echo it.
func readPassword(r io.Reader, prompt io.Writer) (string, error) {
	if f, ok := r.(*os.File); ok && term.IsTerminal(int(f.Fd())) {
		say(prompt, "Password: ")
		b, err := term.ReadPassword(int(f.Fd()))
		say(prompt, "\n")
		if err != nil {
			return "", fmt.Errorf("reading the password: %w", err)
		}
		return string(b), nil
	}
	line, err := bufio.NewReader(r).ReadString('\n')
	// A last line without a line ending still counts.
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		return "", errors.New("no password on standard input: send it as the first line")
	}
	return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), nil
}
