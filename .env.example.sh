export ANALYZER_API_PORT=8080
export ANALYZER_API_ARCHIVE_DIR=archives
export ANALYZER_API_ADMIN_DATABASE_URL="postgres://analyzeradmin:analyzeradmin@127.0.0.1:5432/analyzerapidb?sslmode=disable"
export ANALYZER_API_APP_DATABASE_URL="postgres://analyzerapp:analyzerapp@127.0.0.1:5432/analyzerapidb?sslmode=disable"

# If the following variables are empty, Analyzer API uses default
# values:
export ANALYZER_API_MAX_NUM_JOBS=4
export ANALYZER_API_LOG_LEVEL=DEBUG

# Uncomment for Colima, see:
# https://golang.testcontainers.org/system_requirements/using_colima/
#
# export DOCKER_HOST="unix://${HOME}/.config/colima/default/docker.sock"
# export TESTCONTAINERS_DOCKER_SOCKET_OVERRIDE=/var/run/docker.sock
