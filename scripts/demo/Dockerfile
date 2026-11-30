# VHS bringt kein git mit; heddle braucht es für Repo, Worktrees und Merges.
FROM ghcr.io/charmbracelet/vhs:latest

USER root
RUN apt-get update \
  && apt-get install -y --no-install-recommends git \
  && rm -rf /var/lib/apt/lists/*
USER vhs
