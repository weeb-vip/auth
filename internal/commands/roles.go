package commands

import (
	"fmt"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/weeb-vip/auth/internal/db"
	"github.com/weeb-vip/auth/internal/roles"
	"github.com/weeb-vip/auth/internal/services/account"
	"github.com/weeb-vip/auth/internal/services/account/repositories"
)

// cliActor is recorded as granted_by for grants made from the CLI.
const cliActor = "cli"

func configureRolesCommand(rootCmd *cobra.Command) {
	rootCmd.AddCommand(newRolesCommand(func() account.AccountServiceImpl {
		database := db.GetDBService()

		return account.NewAccountService(
			repositories.NewAccountRepository(database),
			repositories.NewRoleRepository(database),
		)
	}))
}

// newRolesCommand builds `roles grant|revoke|list`. getService is called only
// when a subcommand runs, so --help needs no database.
func newRolesCommand(getService func() account.AccountServiceImpl) *cobra.Command {
	rolesCmd := &cobra.Command{
		Use:   "roles",
		Short: "manage account roles (allowed: " + strings.Join(roles.Allowed(), ", ") + ")",
	}

	grantCmd := &cobra.Command{
		Use:          "grant <username> <role>",
		Short:        "grant a role to the account with this username",
		Args:         cobra.ExactArgs(2), //nolint:mnd
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			svc := getService()

			acc, err := findByUsername(cmd, svc, args[0])
			if err != nil {
				return err
			}

			acc, err = svc.GrantRole(cmd.Context(), cliActor, acc.UserID, args[1])
			if err != nil {
				return err
			}

			cmd.Printf("granted %s to %s (%s); roles now: %s\n",
				roles.Normalize(args[1]), acc.Username, acc.UserID, strings.Join(acc.Roles, ", "))
			cmd.Println("the change reaches the user's token at their next sign-in or refresh (within 15 minutes)")

			return nil
		},
	}

	revokeCmd := &cobra.Command{
		Use:          "revoke <username> <role>",
		Short:        "revoke a role from the account with this username",
		Args:         cobra.ExactArgs(2), //nolint:mnd
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			svc := getService()

			acc, err := findByUsername(cmd, svc, args[0])
			if err != nil {
				return err
			}

			acc, err = svc.RevokeRole(cmd.Context(), "", acc.UserID, args[1])
			if err != nil {
				return err
			}

			cmd.Printf("revoked %s from %s (%s); roles now: %s\n",
				roles.Normalize(args[1]), acc.Username, acc.UserID, strings.Join(acc.Roles, ", "))

			return nil
		},
	}

	listCmd := &cobra.Command{
		Use:          "list",
		Short:        "list every role grant",
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, _ []string) error {
			svc := getService()

			grants, err := svc.ListRoleGrants(cmd.Context())
			if err != nil {
				return err
			}

			out := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0) //nolint:mnd
			fmt.Fprintln(out, "USERNAME\tUSER_ID\tROLE\tGRANTED_AT\tGRANTED_BY")

			for _, grant := range grants {
				username := "?"
				if acc, err := svc.GetAccount(cmd.Context(), grant.UserID); err == nil && acc != nil {
					username = acc.Username
				}

				grantedBy := "-"
				if grant.GrantedBy != nil {
					grantedBy = *grant.GrantedBy
				}

				fmt.Fprintf(out, "%s\t%s\t%s\t%s\t%s\n",
					username, grant.UserID, grant.Role, grant.GrantedAt.UTC().Format(time.RFC3339), grantedBy)
			}

			return out.Flush()
		},
	}

	rolesCmd.AddCommand(grantCmd, revokeCmd, listCmd)

	return rolesCmd
}

func findByUsername(cmd *cobra.Command, svc account.AccountServiceImpl, username string) (*account.Account, error) {
	acc, err := svc.GetAccountByUsername(cmd.Context(), username)
	if err != nil {
		return nil, err
	}

	if acc == nil {
		return nil, fmt.Errorf("no account with username %q", username)
	}

	return acc, nil
}
