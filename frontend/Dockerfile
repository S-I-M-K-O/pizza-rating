FROM nginx:alpine

# Copy only what the browser needs (not the Dockerfile or nginx.conf)
COPY index.html script.js style.css theme-init.js /usr/share/nginx/html/
COPY fonts /usr/share/nginx/html/fonts

# Copy custom nginx config
COPY nginx.conf /etc/nginx/nginx.conf

# Expose port 80
EXPOSE 80

# Start nginx
CMD ["nginx", "-g", "daemon off;"]