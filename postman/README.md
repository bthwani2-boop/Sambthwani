# Postman integration

Use the globally installed Postman CLI and agent plugins. Keep the native workspace binding in `.postman/resources.yaml`. Do not run `postman init` or `postman skills update` here: they copy generic plugin skills into the repository. Use the installed plugin skills instead.

Git and each service owner retain authority over API contracts. Add only actual project-specific Postman resources derived from those contracts; keep credentials, private data and sensitive evidence outside Git. Do not publish resources or run results without authorization; use the supported `--report-events=false` option where applicable. The workspace binding is not production acceptance.
