FROM nginx:alpine

COPY nginx.conf /etc/nginx/nginx.conf
COPY default.conf.template /etc/nginx/templates/default.conf.template
COPY index.html /usr/share/nginx/html/index.html
COPY styles-*.css /usr/share/nginx/html/
# 登录遮罩独立样式必须随镜像发布，否则登录表单会以内联内容显示在工作台顶部。
COPY owner-login.css /usr/share/nginx/html/owner-login.css
COPY screening-local-batch.css /usr/share/nginx/html/screening-local-batch.css
COPY src/ /usr/share/nginx/html/src/

# The Root Server Docker service name is fixed by the single Compose deployment.

EXPOSE 80

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
  CMD wget -q -O /dev/null http://127.0.0.1/ || exit 1
