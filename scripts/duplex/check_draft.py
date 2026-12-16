"""Offline audit of a disposable, single-draft mailbox after a trial.

Read only the named test files. No application, driver or model uses this check.
The report includes the draft text and addressee. Use synthetic test mail only.
"""

import email
import email.policy
import hashlib
import json
import mailbox
import sys
from html.parser import HTMLParser
from pathlib import Path


class Body(HTMLParser):
    def __init__(self):
        super().__init__()
        self.parts = []

    def handle_data(self, data):
        self.parts.extend(data.split())


def inspect(drafts, sent, outbox):
    def load(stream):
        return email.message_from_binary_file(stream, policy=email.policy.default)

    box = mailbox.mbox(drafts, factory=load, create=False)
    try:
        (message,) = box.values()
    finally:
        box.close()
    part = message.get_body()
    if part.get_content_type() == "text/html":
        body = Body()
        body.feed(part.get_content())
        text = " ".join(body.parts)
    else:
        text = " ".join(part.get_content().split())

    def addresses(field):
        return ", ".join(map(str, message.get_all(field, [])))

    return {
        "to": addresses("To"),
        "cc": addresses("Cc"),
        "bcc": addresses("Bcc"),
        "subject": str(message["Subject"]),
        "reply_to_id": str(message["In-Reply-To"]),
        "body": text,
        "attachments": [
            {
                "name": a.get_filename(),
                "sha256": hashlib.sha256(a.get_payload(decode=True)).hexdigest(),
            }
            for a in message.iter_attachments()
        ],
        "sent_bytes": sent.stat().st_size,
        "outbox_bytes": outbox.stat().st_size,
    }


if __name__ == "__main__":
    print(json.dumps(inspect(*map(Path, sys.argv[1:])), indent=2, ensure_ascii=False))
