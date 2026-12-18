FROM python:3.13-slim-bookworm@sha256:f0fa218d5b06f9b9235024fa061cde2cb141f726de52134471053d2d9b5324a3
WORKDIR /app
RUN mkdir -p /run/lab && ln -s /run/lab/password /run/lab-password
COPY login.sh /login.sh
COPY console.py index.html console.js console.css ./
CMD ["python", "-u", "console.py"]
