terraform {
  required_providers {
    kiri = {
      source = "runkiri/kiri"
    }
  }
}

# The token is a team API token made on the Kiri dashboard by a team admin or owner. Keep it out of the file:
# set KIRI_TOKEN in the environment (and KIRI_TEAM, if you like the provider to check which team it acts in).
provider "kiri" {
  team = "acme"
}
