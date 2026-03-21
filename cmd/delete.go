package cmd

import (
	"log"

	"github.com/anerdwithaknife/gh-app/internal/store"
	"github.com/spf13/cobra"
)

var deleteCmd = &cobra.Command{
	Use:   "delete",
	Short: "Delete a saved app from the local database",
	Long:  `Removes a saved GitHub app from the local data store by its slug.`,
	Run: func(cmd *cobra.Command, args []string) {
		db, err := store.NewDefaultStore(false)
		if err != nil {
			log.Fatalf("Error loading store: %v", err)
		}
		defer db.Close()

		slug, _ := cmd.Flags().GetString("slug")

		if err := db.DeleteApp(slug); err != nil {
			log.Fatalf("Error deleting app: %v", err)
		}

		cmd.Printf("App %s deleted successfully\n", slug)
	},
}

func init() {
	rootCmd.AddCommand(deleteCmd)

	deleteCmd.Flags().StringP("slug", "s", "", "The slug of the app to delete")
	deleteCmd.MarkFlagRequired("slug")
}
