A cloud-native web service to process the Enron Email 2015 dataset
(available
[here](https://www.cs.cmu.edu/~enron/enron_mail_20150507.tar.gz). The
service ingests the dataset and provides metrics over HTTP, providing
the following endpoints:

- `POST /start`: Starts the ingestion
- `GET /status`: Returns the following info:
  - Whether the ingestion is completed or not
  - Total number of emails processed
- `GET /top-senders`: Returns the 10 top senders

The system must be runnable locally.
