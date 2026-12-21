"""A placeholder: it prints how to install applygate and exits 1."""
import sys

MESSAGE = 'applygate is a Go program and is not distributed through this registry. This package only\nreserves the name for the applygate project (https://github.com/Flurit/applygate) and runs nothing else.\n\nInstall applygate with one of:\n  brew install Flurit/tap/applygate\n  go install github.com/Flurit/applygate/cmd/applygate@latest\nor see https://github.com/Flurit/applygate/blob/main/docs/install.md\n'


def main() -> None:
    sys.stderr.write(MESSAGE)
    sys.exit(1)
