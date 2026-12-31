resource "kiri_hive_secret" "db_pass" {
  name  = "db_pass"
  value = var.db_password
}

resource "kiri_hive" "demo" {
  name = "demo"

  compose_yaml = <<-YAML
    services:
      api:
        image: nginx:1.27-alpine
        deploy:
          replicas: 3
        x-kiri:
          spread: node
          domains:
            - "app.example.com:80"
          update:
            order: start-first
            parallelism: 1
            failure_action: rollback
          healthcheck:
            http: { path: /, port: 80 }
            interval: 10s
            timeout: 3s
      pg:
        image: postgres:16-alpine
        environment:
          POSTGRES_PASSWORD_FILE: /run/secrets/db_pass
        secrets:
          - db_pass
        volumes:
          - pgdata:/var/lib/postgresql/data
        deploy:
          replicas: 1
        x-kiri:
          node: "${data.kiri_hive_nodes.db.ids[0]}"
          update:
            order: stop-first

    secrets:
      db_pass:
        external: true

    volumes:
      pgdata:
  YAML

  # Force a rolling deploy whenever the encrypted secret rotates.
  triggers = {
    db_pass = tostring(kiri_hive_secret.db_pass.version)
  }

  # Optional in-place scale override via POST /api/v1/hives/demo/scale.
  service_replicas = {
    api = 3
  }

  wait_for_steady = true
  wait_timeout    = "5m"

  depends_on = [kiri_hive_secret.db_pass]
}
