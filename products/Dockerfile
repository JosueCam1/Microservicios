FROM node:24-slim
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci --omit=dev
COPY app.js dynamo.js ./
ENV DB_PATH=/data/products.db
EXPOSE 8003
CMD ["node", "app.js"]
