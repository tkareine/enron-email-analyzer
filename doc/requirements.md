# Enron email analyzer: requirements

A cloud-native web service to process the Enron Email 2015 dataset
(download
[here](https://www.cs.cmu.edu/~enron/enron_mail_20150507.tar.gz)). The
service reads the dataset and provides metrics over HTTP, providing the
following endpoints:

- `POST /start`: Starts the read
- `GET /status`: Returns the following info:
  - Whether the read is completed or not
  - Total number of emails processed
- `GET /top-senders`: Returns the 10 top senders

The system must be runnable locally.
