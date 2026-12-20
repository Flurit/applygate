"""A placeholder: it prints how to install applygate and exits 1."""
import sys

MESSAGE = 'applygate is not published on this registry yet. This package only reserves the name\nfor the applygate project (https://github.com/Flurit/applygate) and runs nothing else.\n\nInstall applygate with one of:\n  brew install Flurit/tap/applygate\n  go install github.com/Flurit/applygate/cmd/applygate@latest\nor see https://github.com/Flurit/applygate/blob/main/docs/install.md\n'


def main() -> None:
    sys.stderr.write(MESSAGE)
    sys.exit(1)
